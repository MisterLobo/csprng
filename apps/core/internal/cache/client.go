package cache

import (
	"context"
	"crypto/sha1"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/csprng/core/internal/resilience"
	valkey "github.com/valkey-io/valkey-go"
)

// errBreakerOpen is the resilience open-circuit signal. It maps to
// pool-exhausted: the pool path is unavailable, so downstream
// denies (see classify).
var errBreakerOpen = resilience.ErrOpenState

// doer is the minimal wire seam: command builder + single-command
// issue + close. valkey.Client satisfies it in production; tests
// inject a real client dialed over net.Pipe (see fakeserver_test.go)
// so the hermetic suite exercises the true wire path with no
// network.
//
// DoCache/DoMultiCache are deliberately ABSENT: client-side caching
// is disabled for counter paths (security condition), enforced by
// DisableCache: true at construction plus the TestNoClientSideCaching
// source scan.
type doer interface {
	B() valkey.Builder
	Do(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult
	Close()
}

// compile-time conformance: the library client satisfies the seam.
var _ doer = (valkey.Client)(nil)

// incrScript atomically increments the counter, arms the TTL only
// on first creation (n == 1), then reads the remaining TTL in the
// same script: one round trip per call (NUMKEYS 1 — ADR-028 D2/D6
// conformance ruling, TKT-206b), no read-then-write race. An
// existing key keeps its original expiry (fixed window — the TTL
// is never extended by later increments). PEXPIRE takes
// milliseconds to match PX precision on the SET path. PTTL is read
// AFTER the arm: reading it first would return -1 on every fresh
// bucket and deny the first request of every window.
//
// Ordering is load-bearing for the retry classification below
// (maybePermanentIncr): INCR is the script's first and only
// mutating command and PTTL is a pure read, so any -ERR proves
// INCR refused before mutating and a retry is safe. Do not reorder
// a mutating command after a read, and do not widen to NUMKEYS n
// without amending the classification (security C6).
const incrScript = `local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
local pttl = redis.call('PTTL', KEYS[1])
return {n, pttl}`

// incrSHA is the EVALSHA digest of incrScript (first-try path; a
// NOSCRIPT reply falls back to EVAL inside the same attempt).
var incrSHA = fmt.Sprintf("%x", sha1.Sum([]byte(incrScript)))

// Client is the slug-bound, closed-op-set Valkey client. The method
// set is exactly {Get, Set, Del, Incr, Ping, Close, Scoped} —
// enforced by TestClosedOpSet via reflection. Any op outside this
// set is a scope addition requiring a ticket + ADR amendment.
type Client struct {
	slug        string
	conn        doer
	retry       resilience.RetryConfig
	breaker     *resilience.Breaker[struct{}]
	opTimeout   time.Duration
	poolTimeout time.Duration
}

// New wires an already-constructed doer (a real valkey.Client in
// production via Dial, or a pipe-dialed client in tests). retry zero
// value selects resilience.DefaultRetryConfig; a nil breaker means
// retry-only (house nil-breaker semantics). Timeouts ≤ 0 select the
// ADR-023-concretized defaults.
func New(slug string, conn doer, retry resilience.RetryConfig, breaker *resilience.Breaker[struct{}], opTimeout, poolTimeout time.Duration) (*Client, error) {
	if err := validateSlug(slug); err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, &Error{Op: "DIAL", Kind: KindUnknown, err: fmt.Errorf("valkey connection is required")}
	}
	if retry.MaxAttempts <= 0 {
		retry = resilience.DefaultRetryConfig
	}
	if opTimeout <= 0 {
		opTimeout = DefaultOpTimeout
	}
	if poolTimeout <= 0 {
		poolTimeout = DefaultPoolTimeout
	}
	return &Client{slug: slug, conn: conn, retry: retry, breaker: breaker, opTimeout: opTimeout, poolTimeout: poolTimeout}, nil
}

// buildClientOption renders the library options for cfg. Every flag
// here is a reviewed contract term (asserted hermetically by
// TestClientOptionContract without dialing):
//
//   - ForceSingleClient: single-node Valkey for v1 (caching.md §7) —
//     skips CLUSTER SLOTS probing on init.
//   - DisableCache: client-side caching off; counters must never
//     read stale (security condition; never DoCache on these paths).
//   - DisableRetry: library-level read retry off — ALL retry behavior
//     is owned by resilience.Do so typed errors stay deterministic
//     (one library attempt per resilience attempt).
//   - BlockingPoolSize: the VALKEY_POOL_SIZE checkout bound.
//   - Dialer.Timeout: VALKEY_DIAL_TIMEOUT per-connection budget.
//   - Username "default": per-tenant ACLs deferred; default-user is
//     the accepted dev posture per TKT-163 Scope.
func buildClientOption(cfg Config, tlsCfg *tls.Config) valkey.ClientOption {
	return valkey.ClientOption{
		InitAddress:       []string{cfg.Addr},
		Username:          "default",
		Password:          cfg.Password,
		ClientName:        "csprng-cache",
		TLSConfig:         tlsCfg,
		ForceSingleClient: true,
		DisableCache:      true,
		DisableRetry:      true,
		BlockingPoolSize:  cfg.PoolSize,
		Dialer:            net.Dialer{Timeout: cfg.DialTimeout},
	}
}

// Dial constructs the production client for cfg and fails fast with
// a typed error: AUTH/TLS/dial failures surface here at startup
// (Ping under the pool budget), never as a first-request surprise.
// The caller owns the returned Client (Close on shutdown; see the
// Deps.Cache wiring in server.go).
func Dial(ctx context.Context, cfg Config) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	host, _, _ := net.SplitHostPort(cfg.Addr)
	tlsCfg, err := BuildTLSConfig(cfg.TLSCAPath, host)
	if err != nil {
		return nil, err
	}
	conn, err := valkey.NewClient(buildClientOption(cfg, tlsCfg))
	if err != nil {
		return nil, wrap("DIAL", ctx.Err(), err)
	}
	c, err := New(cfg.Slug, conn, resilience.RetryConfig{
		MaxAttempts:     2,
		InitialInterval: 100 * time.Millisecond,
		MaxInterval:     time.Second,
		Multiplier:      2.0,
	}, resilience.NewBreaker[struct{}]("valkey-cache", nil), cfg.OpTimeout, cfg.PoolTimeout)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if err := c.Ping(ctx); err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}

// Scoped returns a tenant-scoped handle sharing the pool: same
// connections, new {slug}: binding. This is the tenant-scoped
// construction helper — one pool per process, scope per tenant.
func (c *Client) Scoped(slug string) (*Client, error) {
	if err := validateSlug(slug); err != nil {
		return nil, err
	}
	cp := *c
	cp.slug = slug
	return &cp, nil
}

// Close releases the pool (best-effort teardown at exit; errors are
// not reported — server.go precedent for pool teardown).
func (c *Client) Close() error {
	if c != nil && c.conn != nil {
		c.conn.Close()
	}
	return nil
}

// Get reads key. Miss is not an error: (value, found=false, err=nil).
// The key must carry the {slug}: prefix (rejected, never formatted).
func (c *Client) Get(ctx context.Context, key string) (string, bool, error) {
	if err := checkPrefixed(c.slug, key); err != nil {
		return "", false, err
	}
	var (
		value string
		miss  = true
	)
	err := c.roundTrip(ctx, "GET", func(actx context.Context) error {
		res := c.conn.Do(actx, c.conn.B().Get().Key(key).Build())
		if rerr := res.Error(); rerr != nil {
			if valkey.IsValkeyNil(rerr) {
				miss = true
				return nil
			}
			return rerr
		}
		v, rerr := res.ToString()
		if rerr != nil {
			return rerr
		}
		value, miss = v, false
		return nil
	})
	if err != nil {
		return "", false, err
	}
	return value, !miss, nil
}

// Set writes key=value with TTL at creation. ttl must be ≥ 1ms
// (PX precision; sub-millisecond would round to instant-expiry and
// is rejected, never coerced — same rule as TTL ≤ 0).
func (c *Client) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	if err := checkPrefixed(c.slug, key); err != nil {
		return err
	}
	if _, err := ttlMillis("SET", ttl); err != nil {
		return err
	}
	return c.roundTrip(ctx, "SET", func(actx context.Context) error {
		res := c.conn.Do(actx, c.conn.B().Set().Key(key).Value(value).Px(ttl).Build())
		return res.Error()
	})
}

// Del deletes exactly key (delete-only invalidation per ADR-023:31 —
// the client exposes no update-in-place path).
func (c *Client) Del(ctx context.Context, key string) error {
	if err := checkPrefixed(c.slug, key); err != nil {
		return err
	}
	return c.roundTrip(ctx, "DEL", func(actx context.Context) error {
		res := c.conn.Do(actx, c.conn.B().Del().Key(key).Build())
		return res.Error()
	})
}

// Incr atomically increments key, arming ttl on first creation via
// Lua (EVALSHA with EVAL fallback inside one attempt — no
// read-then-write race). It returns the post-increment count and
// the PTTL-derived remaining window from the same script (ADR-028
// D5) — no extra round trip, no new command, no extra method, and
// the closed op set is unchanged. A non-positive remaining window
// means no TTL is armed; the consumer treats that as an
// unavailable counter, never as "over limit".
//
// Non-idempotency carve-out (QA-major follow-up): INCR retries
// ONLY on failures proving the server never executed the script
// (server error replies — see maybePermanentIncr). Transport
// failures, timeouts, and parse anomalies stop after one attempt:
// the reply may have been lost after execution, and a retry would
// double-count. Fail-closed deny is preserved either way.
func (c *Client) Incr(ctx context.Context, key string, ttl time.Duration) (count int64, resetIn time.Duration, err error) {
	if err := checkPrefixed(c.slug, key); err != nil {
		return 0, 0, err
	}
	ms, err := ttlMillis("INCR", ttl)
	if err != nil {
		return 0, 0, err
	}
	arg := strconv.FormatInt(ms, 10)
	var n, pttlMs int64
	err = c.roundTripMarked(ctx, "INCR", maybePermanentIncr, func(actx context.Context) error {
		res := c.conn.Do(actx, c.conn.B().Evalsha().Sha1(incrSHA).Numkeys(1).Key(key).Arg(arg).Build())
		if rerr := res.Error(); rerr != nil {
			if !isNoScript(rerr) {
				return rerr
			}
			res = c.conn.Do(actx, c.conn.B().Eval().Script(incrScript).Numkeys(1).Key(key).Arg(arg).Build())
			if rerr := res.Error(); rerr != nil {
				return rerr
			}
		}
		arr, rerr := res.ToArray()
		if rerr != nil {
			return rerr
		}
		if len(arr) != 2 {
			return fmt.Errorf("INCR table reply has %d elements, want {count, pttl-ms}", len(arr))
		}
		if n, rerr = arr[0].AsInt64(); rerr != nil {
			return rerr
		}
		if pttlMs, rerr = arr[1].AsInt64(); rerr != nil {
			return rerr
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return n, time.Duration(pttlMs) * time.Millisecond, nil
}

// Ping proves liveness (dial-time fail-fast + live gate). The +PONG
// body is asserted so protocol confusion (plaintext at a TLS
// listener dies as EOF; anything else dies here) cannot read as
// healthy.
func (c *Client) Ping(ctx context.Context) error {
	return c.roundTrip(ctx, "PING", func(actx context.Context) error {
		res := c.conn.Do(actx, c.conn.B().Ping().Build())
		if rerr := res.Error(); rerr != nil {
			return rerr
		}
		s, rerr := res.ToString()
		if rerr != nil {
			return rerr
		}
		if s != "PONG" {
			return fmt.Errorf("unexpected PING reply %q", s)
		}
		return nil
	})
}

// roundTrip executes issue under the house composition
// (resilience.Do: breaker outer, backoff inner) within the pool
// budget. Deterministic failures (AUTH/TLS/parse/validation) are
// marked Permanent so they deny fast instead of burning the budget.
func (c *Client) roundTrip(ctx context.Context, op string, issue func(context.Context) error) error {
	return c.roundTripMarked(ctx, op, maybePermanent, issue)
}

// roundTripMarked is roundTrip with a per-op retry-control policy.
// INCR passes maybePermanentIncr (non-idempotent carve-out); every
// other op uses maybePermanent. The resilience.Do composition is
// identical — only the stop/continue line moves.
func (c *Client) roundTripMarked(ctx context.Context, op string, mark func(error) error, issue func(context.Context) error) error {
	ctx, cancel := c.withBudget(ctx)
	defer cancel()
	_, err := resilience.Do(ctx, c.breaker, &c.retry, func() (struct{}, error) {
		// Per-attempt deadline: ALWAYS bounded by opTimeout,
		// nested inside the pool/caller budget — whichever fires
		// first wins. (An earlier revision skipped this when the
		// outer ctx already carried the pool deadline, which
		// collapsed the dial- vs op-timeout split: every attempt
		// waited out the full pool budget. TestOpTimeout pins
		// the nesting.)
		actx := ctx
		var cancelAttempt context.CancelFunc = func() {}
		if c.opTimeout > 0 {
			actx, cancelAttempt = context.WithTimeout(ctx, c.opTimeout)
		}
		err := issue(actx)
		cancelAttempt()
		if err != nil {
			return struct{}{}, mark(err)
		}
		return struct{}{}, nil
	})
	if err != nil {
		return wrap(op, ctx.Err(), unpermanent(err))
	}
	return nil
}

// withBudget caps the operation at now+poolTimeout when the caller
// deadline is absent or further out; a sooner caller deadline wins.
// This is the VALKEY_POOL_TIMEOUT concretization: the caller never
// waits past the pool budget beyond its own deadline.
func (c *Client) withBudget(ctx context.Context) (context.Context, context.CancelFunc) {
	noop := func() {}
	if c.poolTimeout <= 0 {
		return ctx, noop
	}
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) <= c.poolTimeout {
		return ctx, noop
	}
	return context.WithTimeout(ctx, c.poolTimeout)
}

// maybePermanent marks deterministic failures so resilience.Do
// stops immediately. Raw library/server errors are classified by
// cause (no ctx): AUTH/TLS rejections and response parse errors
// never succeed on retry.
func maybePermanent(err error) error {
	var ce *Error
	if errors.As(err, &ce) {
		switch ce.Kind {
		case KindAuth, KindTLS:
			return permanent(err)
		default:
			return err
		}
	}
	if valkey.IsParseErr(err) {
		return permanent(err)
	}
	switch classify(nil, err) {
	case KindAuth, KindTLS:
		return permanent(err)
	default:
		return err
	}
}

// maybePermanentIncr is the INCR attempt-budget carve-out
// (QA-major follow-up): INCR is non-idempotent, so only failures
// proving the server never executed the script may ride the retry
// budget — server error replies. Every other class stops after one
// attempt and denies fail-closed:
//
//   - AUTH/TLS rejections stay Permanent (deterministic: fast deny,
//     no budget burn — proven unexecuted, but never worth retrying).
//   - Transport failures and timeouts are AMBIGUOUS (the reply may
//     have been lost after execution) — retrying would
//     double-count, so they stop.
//   - Parse anomalies and Nil replies arrive post-execution (or
//     without one, unprovable) — never recount.
//
// Lua-ordering rationale for the retryable class: the script's only
// mutation (INCR) is its first command. A server -ERR means INCR
// itself refused (wrong-type key — nothing ran) or the server
// refused the script wholesale (LOADING/OOM/BUSY/NOSCRIPT-shape —
// nothing ran). PEXPIRE with a client-validated positive ms cannot
// fail on an existing key, so no realistic "mutated then errored"
// shape exists. NOSCRIPT never reaches this function (fallback
// inside the attempt); a NOSCRIPT on the fallback EVAL is a server
// bug and is treated as ambiguous (stop).
func maybePermanentIncr(err error) error {
	if valkey.IsValkeyNil(err) {
		return permanent(err)
	}
	if _, ok := valkey.IsValkeyErr(err); ok {
		switch classify(nil, err) {
		case KindAuth, KindTLS:
			return permanent(err)
		default:
			return err // proven unexecuted: may retry within budget
		}
	}
	return permanent(err) // transport/timeout/parse/unknown: ambiguous ⇒ single attempt
}

// isNoScript reports the NOSCRIPT reply that triggers the
// EVALSHA→EVAL fallback (script cache cold on a fresh server).
func isNoScript(err error) bool {
	return strings.Contains(err.Error(), "NOSCRIPT")
}

// ttlMillis enforces the TTL discipline: TTL ≤ 0 rejected, never
// coerced; sub-millisecond rejected (PX precision would round it to
// instant-expiry). Both are validation errors (no wire touched).
func ttlMillis(op string, ttl time.Duration) (int64, error) {
	if ttl <= 0 {
		return 0, &Error{Op: op, Kind: KindUnknown, err: fmt.Errorf("ttl must be positive, got %s", ttl)}
	}
	ms := ttl.Milliseconds()
	if ms <= 0 {
		return 0, &Error{Op: op, Kind: KindUnknown, err: fmt.Errorf("ttl must be at least 1ms, got %s", ttl)}
	}
	return ms, nil
}
