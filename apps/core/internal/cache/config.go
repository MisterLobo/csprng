package cache

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/csprng/core/internal/config"
)

// Tunables concretized from ADR-023:32 (targets, not locked values).
const (
	// DefaultPoolSize bounds the blocking/dedicated checkout pool
	// (VALKEY_POOL_SIZE). The multiplexed pipeline pool stays
	// library-managed: multiplexing shares few connections
	// efficiently, so the 10-target binds checkout, not sockets.
	DefaultPoolSize = 10
	// DefaultPoolTimeout (VALKEY_POOL_TIMEOUT) is the overall budget
	// for one logical operation INCLUDING resilience retries. It
	// caps the caller: a further-out (or absent) caller deadline is
	// shortened to now+PoolTimeout; a sooner caller deadline wins.
	DefaultPoolTimeout = 5 * time.Second
	// DefaultDialTimeout (VALKEY_DIAL_TIMEOUT) bounds establishing
	// each pooled connection (probe-dialer 3s precedent in
	// server/health.go).
	DefaultDialTimeout = 3 * time.Second
	// DefaultOpTimeout (VALKEY_OP_TIMEOUT) is the per-attempt
	// command deadline, applied only when the caller ctx carries no
	// deadline of its own. Dial- vs op-timeout split per TKT-163.
	DefaultOpTimeout = 2 * time.Second
	// valkeyTLSPort is the only permitted port. No plaintext-6379
	// fallback by design: the client must prove the production path.
	valkeyTLSPort = "6380"
	// devDefaultPassword is the dev-only fallback credential. Single
	// owner is config.ValkeyDevDefaultPassword (TKT-169) — this alias
	// keeps the construction contract byte-identical while the next
	// rotation touches one implementation. It must never leave dev:
	// absent-in-prod is a fail-closed startup error (see
	// resolvePassword).
	devDefaultPassword = config.ValkeyDevDefaultPassword
)

// Config is the env-driven Valkey client configuration. Load with
// LoadConfigFromEnv, then Dial.
type Config struct {
	// Addr is host:port; the port MUST be 6380 (verify-full TLS).
	Addr string
	// Slug binds every key to {slug}: at construction. Required.
	Slug string
	// Password is the resolved credential (explicit VALKEY_PASSWORD
	// > VALKEY_URL-embedded > dev default). Empty after resolution
	// in production is a fail-closed error, never a default.
	Password string
	// UsingDevDefault reports that Password fell back to the dev
	// default (dev only — always false in production).
	UsingDevDefault bool
	// TLSCAPath is VALKEY_TLS_CA; empty selects system roots.
	TLSCAPath string
	// PoolSize bounds the checkout pool (default 10).
	PoolSize int
	// PoolTimeout is the overall per-operation budget incl. retries
	// (default 5s).
	PoolTimeout time.Duration
	// DialTimeout bounds each pooled connection establishment
	// (default 3s).
	DialTimeout time.Duration
	// OpTimeout is the per-attempt deadline (default 2s). It nests
	// inside the caller/pool deadlines: every attempt is bounded
	// by opTimeout AND the outer budget, whichever fires first.
	OpTimeout time.Duration
	// Env is the deployment environment (CSPRNG_ENV, then ENV;
	// default "development"). Production iff "production".
	Env string
}

// LoadConfigFromEnv resolves Config from the environment:
//
//	VALKEY_ADDR            host:port (default localhost:6380)
//	VALKEY_URL             rediss://[default:]<pw>@host:port fallback for
//	                       addr + password (TLS scheme only)
//	VALKEY_PASSWORD        explicit credential (wins over URL-embedded)
//	VALKEY_TLS_CA          CA bundle path (empty → system roots)
//	VALKEY_POOL_SIZE       checkout pool bound (default 10)
//	VALKEY_POOL_TIMEOUT    overall op budget incl. retries (default 5s)
//	VALKEY_DIAL_TIMEOUT    per-connection establishment (default 3s)
//	VALKEY_OP_TIMEOUT      per-attempt deadline (default 2s)
//	CSPRNG_ENV / ENV       environment (default development)
//
// slug is a parameter, not env: the tenant scope is chosen by the
// constructing slice, never ambient. Rotation is env-only (restart
// to rotate); the process never re-reads credentials.
func LoadConfigFromEnv(slug string) (Config, error) {
	cfg := Config{
		Addr:        strings.TrimSpace(config.GetEnv("VALKEY_ADDR", "")),
		Slug:        slug,
		Password:    strings.TrimSpace(config.GetEnv("VALKEY_PASSWORD", "")),
		TLSCAPath:   strings.TrimSpace(config.GetEnv("VALKEY_TLS_CA", "")),
		PoolSize:    getIntEnv("VALKEY_POOL_SIZE", DefaultPoolSize),
		PoolTimeout: config.GetDurationEnv("VALKEY_POOL_TIMEOUT", DefaultPoolTimeout),
		DialTimeout: config.GetDurationEnv("VALKEY_DIAL_TIMEOUT", DefaultDialTimeout),
		OpTimeout:   config.GetDurationEnv("VALKEY_OP_TIMEOUT", DefaultOpTimeout),
		Env:         resolveEnv(),
	}
	if rawURL := strings.TrimSpace(config.GetEnv("VALKEY_URL", "")); rawURL != "" {
		addr, pw, err := parseValkeyURL(rawURL)
		if err != nil {
			return Config{}, err
		}
		if cfg.Addr == "" {
			cfg.Addr = addr
		}
		if cfg.Password == "" {
			cfg.Password = pw
		}
	}
	if cfg.Addr == "" {
		cfg.Addr = "localhost:" + valkeyTLSPort
	}
	return cfg, cfg.Validate()
}

// resolveEnv reads the deployment environment: CSPRNG_ENV wins,
// then ENV, defaulting to development (two-key pattern precedent:
// resolveShutdownTimeout in server.go).
func resolveEnv() string {
	if v := strings.TrimSpace(config.GetEnv("CSPRNG_ENV", "")); v != "" {
		return v
	}
	return config.GetEnv("ENV", "development")
}

// IsProduction reports whether cfg targets production.
func (c Config) IsProduction() bool { return strings.EqualFold(strings.TrimSpace(c.Env), "production") }

// Validate enforces the construction contract. Validation runs
// before any wire is touched: bad config surfaces here, never as a
// connect/query failure.
func (c *Config) Validate() error {
	if err := validateSlug(c.Slug); err != nil {
		return err
	}
	host, port, err := net.SplitHostPort(c.Addr)
	if err != nil || strings.TrimSpace(host) == "" {
		return &Error{Op: "DIAL", Kind: KindUnknown, err: fmt.Errorf("valkey addr must be host:port, got %q", c.Addr)}
	}
	if port != valkeyTLSPort {
		return &Error{Op: "DIAL", Kind: KindUnknown, err: fmt.Errorf("valkey port must be %s (verify-full TLS), got %q — no plaintext fallback", valkeyTLSPort, port)}
	}
	if err := c.resolvePassword(); err != nil {
		return err
	}
	if c.PoolSize <= 0 {
		c.PoolSize = DefaultPoolSize
	}
	for _, d := range []*time.Duration{&c.PoolTimeout, &c.DialTimeout, &c.OpTimeout} {
		if *d <= 0 {
			// Durations already fail closed to defaults at parse
			// time (GetDurationEnv); this guards struct-literal
			// construction bypassing the env loader.
			switch d {
			case &c.PoolTimeout:
				*d = DefaultPoolTimeout
			case &c.DialTimeout:
				*d = DefaultDialTimeout
			default:
				*d = DefaultOpTimeout
			}
		}
	}
	return nil
}

// resolvePassword applies the credential precedence (explicit >
// URL-embedded > dev default) with the absent-in-prod fail-closed
// rule: a dev-default credential in production is a startup error,
// not a connection attempt. Secrets never enter error text — the
// error names the missing variable, never the value.
func (c *Config) resolvePassword() error {
	if c.Password != "" {
		c.UsingDevDefault = false
		return nil
	}
	if c.IsProduction() {
		return &Error{Op: "DIAL", Kind: KindAuth, err: fmt.Errorf("valkey password absent in production: set VALKEY_PASSWORD (restart to rotate)")}
	}
	c.Password = devDefaultPassword
	c.UsingDevDefault = true
	return nil
}

// parseValkeyURL extracts host:port + password from a rediss:// URL.
// Only the TLS scheme is accepted: redis:// (plaintext) and anything
// else are rejected — the client must prove the production path.
// The returned address is re-validated (port 6380) by Validate;
// credentials in the error are never echoed.
func parseValkeyURL(raw string) (addr, pw string, err error) {
	u, perr := url.Parse(raw)
	if perr != nil || u.Host == "" {
		return "", "", &Error{Op: "DIAL", Kind: KindUnknown, err: fmt.Errorf("VALKEY_URL is not a valid URL")}
	}
	if !strings.EqualFold(u.Scheme, "rediss") {
		return "", "", &Error{Op: "DIAL", Kind: KindUnknown, err: fmt.Errorf("VALKEY_URL scheme must be rediss:// (TLS); plaintext rejected")}
	}
	if u.User != nil {
		if p, ok := u.User.Password(); ok {
			pw = p
		}
	}
	return u.Host, pw, nil
}

// getIntEnv parses a positive-int env var, failing closed to
// fallback on unset/garbage/non-positive (GetDurationEnv precedent
// for durations).
func getIntEnv(key string, fallback int) int {
	raw := strings.TrimSpace(config.GetEnv(key, ""))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}
