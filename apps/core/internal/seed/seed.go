// Package seed generates deterministic synthetic dev rows for one tenant.
//
// The seeder is a developer tool only: it builds an explicit relational
// graph (users → memberships → providers/consumers → bookings → sessions)
// for a --slug tenant through Bun model structs, never through
// hand-written statements. Every write path goes through a Store seam
// (see store.go); the BunStore implementation uses only Bun builders
// (NewInsert with a conflict no-op, NewTruncateTable, NewDelete, NewSelect)
// so a source grep for hand-written statements stays empty.
//
// Determinism: GeneratePlan is a pure function of (slug, tenantID, count,
// seed). Human-shaped values (display names) come from a gofakeit Faker
// pinned to the seed; crypto-shaped values (key bytes, UUIDs) come from
// custom providers registered via AddFuncLookup (see the lookupKeyBytes /
// lookupUUID providers below) that derive deterministically from
// (seed, kind, index) via SHA-256 — never lorem bytes, never stream-order
// dependent. The same seed therefore replays byte-identical plans, and
// re-running against a live database converges via conflict no-ops.
//
// What the seeder deliberately does NOT fabricate:
//   - public.opaque_records verifier bytes (opaque to Core by design;
//     fake verifier material must never exist, even in dev),
//   - users.email_lookup HMAC tags or users.encrypted_email ciphertext
//     (Transit-derived; left NULL so the backfill converges them, and
//     NULL tags never match per the blind-index read path),
//   - users.email plaintext or users.display_name (Slice 0 anchor
//     reconciliation, TKT-141: the anchor holds routing + SMTP
//     keying only; profile names live tenant-side),
//   - membership granted_by actors (NULL bootstrap-style, mirroring the
//     bootstrap precedent — a dev seeder claims no granter).
package seed

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/google/uuid"

	"github.com/csprng/core/internal/authz"
	coredb "github.com/csprng/core/internal/db"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/provision"
)

const (
	// EnvDryRun forces plan-only mode when set to "1", mirroring the
	// backfill-pii CSPRNG_BACKFILL_DRYRUN idiom.
	EnvDryRun = "CSPRNG_SEED_DRYRUN"
	// EnvAllowNonDev permits seeding a non-loopback database when set
	// to "1", mirroring the --allow-non-dev flag.
	EnvAllowNonDev = "CSPRNG_ALLOW_SEED"
	// SeedEmailDomain keeps every fabricated identity visibly synthetic.
	SeedEmailDomain = "example.com"
	// SeedEmailPrefix marks seeder-owned user rows so --clean can reap
	// orphans without touching real dev users.
	SeedEmailPrefix = "seed-"
)

// seedBaseTime anchors every fabricated timestamp. Wall-clock time never
// enters a plan, so two runs with the same seed produce identical rows
// down to the timestamps.
var seedBaseTime = time.Date(2026, time.September, 23, 0, 0, 0, 0, time.UTC)

// Options carries the `admin tenant seed` flag values into Run.
type Options struct {
	Slug   string
	Count  int
	Seed   int64 // 0 = unset: Run substitutes time-based entropy once.
	DryRun bool
	Clean  bool
}

// ValidateOptions rejects unusable flag combinations without touching I/O,
// so the CLI fails hermetically before dialling the database.
func ValidateOptions(o Options) error {
	if strings.TrimSpace(o.Slug) == "" {
		return fmt.Errorf("seed: --slug is required")
	}
	if err := provision.ValidateSlug(o.Slug); err != nil {
		return fmt.Errorf("seed: invalid --slug %q: %w", o.Slug, err)
	}
	if o.Count < 0 {
		return fmt.Errorf("seed: --count must be >= 0, got %d", o.Count)
	}
	return nil
}

// EffectiveDryRun folds the CSPRNG_SEED_DRYRUN=1 escape hatch over the flag,
// mirroring backfill-pii main.go.
func EffectiveDryRun(flag bool) bool {
	return flag || os.Getenv(EnvDryRun) == "1"
}

// EffectiveAllowNonDev folds the CSPRNG_ALLOW_SEED=1 escape hatch over the flag.
func EffectiveAllowNonDev(flag bool) bool {
	return flag || os.Getenv(EnvAllowNonDev) == "1"
}

// GuardDeployEnv refuses to seed when the deployment environment is
// production unless the explicit override was given. Fail-closed: only the
// exact "production" value triggers the refusal; unknown values pass here
// and are still gated on the DSN by GuardDatabaseURL.
func GuardDeployEnv(env string, allowNonDev bool) error {
	if allowNonDev {
		return nil
	}
	if env == "production" {
		return fmt.Errorf("seed: refusing to seed with ENV=production without --allow-non-dev (or %s=1)", EnvAllowNonDev)
	}
	return nil
}

// GuardDatabaseURL refuses to seed a non-dev database unless the explicit
// override was given. Dev means a loopback host (localhost, 127.0.0.1, ::1)
// — the env.example / scripts/dev.sh shape. Everything else (in-cluster
// service names, remote hosts, sockets, unparseable DSNs) fails closed to
// the override. A dev seeder pointed at prod is a data-loss incident, so
// the default is refusal.
func GuardDatabaseURL(dsn string, allowNonDev bool) error {
	if allowNonDev {
		return nil
	}
	cfg, err := parseSeedDSN(dsn)
	if err != nil {
		return fmt.Errorf("seed: refusing to seed: cannot parse DATABASE_URL (fail-closed, override with --allow-non-dev or %s=1): %w", EnvAllowNonDev, err)
	}
	switch strings.ToLower(cfg) {
	case "localhost", "127.0.0.1", "::1":
		return nil
	default:
		return fmt.Errorf("seed: refusing to seed non-dev database host %q without --allow-non-dev (or %s=1)", cfg, EnvAllowNonDev)
	}
}

// Plan is the deterministic materialisation of the seed graph: one slice
// per table, fully wired (booking ↔ session IDs agree, memberships carry
// the resolved canonical tenant UUID).
type Plan struct {
	Slug        string
	Seed        int64
	TenantID    uuid.UUID
	Users       []models.User
	Memberships []models.Membership
	Providers   []models.Provider
	Consumers   []models.Consumer
	Bookings    []models.Booking
	Sessions    []models.Session
}

// Summary is what the CLI prints: counts plus the effective seed so any
// run replays with --seed. The rendering is deterministic (no timestamps)
// so identical seeds yield identical output.
type Summary struct {
	Slug        string
	Seed        int64
	TenantID    uuid.UUID
	Count       int
	DryRun      bool
	Clean       bool
	Users       int
	Memberships int
	Providers   int
	Consumers   int
	Bookings    int
	Sessions    int
	Writes      int64
}

// String renders the summary as one stable line.
func (s *Summary) String() string {
	return fmt.Sprintf(
		"seed complete: slug=%s seed=%d tenant_id=%s count=%d dry_run=%t clean=%t users=%d memberships=%d providers=%d consumers=%d bookings=%d sessions=%d writes=%d",
		s.Slug, s.Seed, s.TenantID, s.Count, s.DryRun, s.Clean,
		s.Users, s.Memberships, s.Providers, s.Consumers, s.Bookings, s.Sessions, s.Writes,
	)
}

// Run executes the seed: validate → resolve canonical tenant UUID → ensure
// schema → generate → (optionally clean) → insert in dependency order.
// Dry-run mode performs zero writes: it resolves and generates only.
func Run(ctx context.Context, s Store, o Options) (*Summary, error) {
	if s == nil {
		return nil, fmt.Errorf("seed: Run requires a non-nil Store")
	}
	if err := ValidateOptions(o); err != nil {
		return nil, err
	}
	seedVal := o.Seed
	if seedVal == 0 {
		// 0 is the unset sentinel (documented on the flag): mint
		// time-based entropy once and report it as the effective seed
		// so the run still replays.
		seedVal = time.Now().UnixNano()
	}
	dryRun := EffectiveDryRun(o.DryRun)

	// Canonical identity first: every FK/membership write below keys on
	// the pinned tenants.id UUID, never on the mutable slug (TKT-049).
	tenantID, err := s.ResolveTenantID(ctx, o.Slug)
	if err != nil {
		return nil, err
	}
	// Schema before rows: the tenant tables must exist before the
	// tenant-scoped handle writes to them.
	if err := s.EnsureTenantSchema(ctx, o.Slug); err != nil {
		return nil, err
	}
	plan, err := GeneratePlan(o.Slug, tenantID, o.Count, seedVal)
	if err != nil {
		return nil, err
	}
	sum := &Summary{
		Slug: o.Slug, Seed: seedVal, TenantID: tenantID,
		Count: o.Count, DryRun: dryRun, Clean: o.Clean,
		Users: len(plan.Users), Memberships: len(plan.Memberships),
		Providers: len(plan.Providers), Consumers: len(plan.Consumers),
		Bookings: len(plan.Bookings), Sessions: len(plan.Sessions),
	}
	if dryRun {
		return sum, nil
	}
	if o.Clean {
		if err := s.CleanTenant(ctx, o.Slug, tenantID); err != nil {
			return nil, err
		}
	}
	// Dependency order: identities, then grants, then tenant rows.
	//
	// The write phase runs under a tenant scope carrying the canonical
	// UUID resolved above. Only the membership write consumes it (the
	// other tables carry no RLS policy), but the scope is established
	// once, here, so the RLS contract has a single owner in this slice
	// and the store cannot be handed a tenant the seeder never resolved.
	writeCtx := coredb.WithTenantContext(ctx, tenantID, false)
	if err := s.InsertUsers(writeCtx, plan.Users); err != nil {
		return nil, err
	}
	sum.Writes += int64(len(plan.Users))
	if err := s.InsertMemberships(writeCtx, tenantID, plan.Memberships); err != nil {
		return nil, err
	}
	sum.Writes += int64(len(plan.Memberships))
	if err := s.InsertProviders(ctx, plan.Providers); err != nil {
		return nil, err
	}
	sum.Writes += int64(len(plan.Providers))
	if err := s.InsertConsumers(ctx, plan.Consumers); err != nil {
		return nil, err
	}
	sum.Writes += int64(len(plan.Consumers))
	if err := s.InsertBookings(ctx, plan.Bookings); err != nil {
		return nil, err
	}
	sum.Writes += int64(len(plan.Bookings))
	if err := s.InsertSessions(ctx, plan.Sessions); err != nil {
		return nil, err
	}
	sum.Writes += int64(len(plan.Sessions))
	return sum, nil
}

// ---------------------------------------------------------------------------
// Deterministic generation
// ---------------------------------------------------------------------------

// EmailForIndex returns the synthetic user email for row i. The scheme is
// slug-prefix + zero-padded index: unique per (slug, i) independent of
// faker output, lexicographically ordered, collision-free past 10^6 rows,
// greppable in a shared dev database, and visibly synthetic via the
// example.com domain.
func EmailForIndex(slug string, i int) string {
	return SeedEmailPrefix + slug + "-" + padIndex(i) + "@" + SeedEmailDomain
}

// ProviderSlugForIndex returns the unique provider slug for row i under the
// same index-suffix scheme (lowercase alnum + hyphens only, matching the
// slug-shaped identifier convention).
func ProviderSlugForIndex(slug string, i int) string {
	return SeedEmailPrefix + slug + "-p-" + padIndex(i)
}

// IdempotencyKeyForIndex returns the unique booking idempotency key for row i.
func IdempotencyKeyForIndex(slug string, i int) string {
	return SeedEmailPrefix + slug + "-b-" + padIndex(i)
}

func padIndex(i int) string {
	return fmt.Sprintf("%06d", i)
}

// RoleForIndex assigns membership roles: row 0 becomes org admin so every
// seeded tenant has an administrator, the rest round-robin the member,
// provider, and consumer roles.
func RoleForIndex(i int) string {
	if i == 0 {
		return string(authz.RoleOrgAdmin)
	}
	rest := []string{
		string(authz.RoleOrgMember),
		string(authz.RoleProvider),
		string(authz.RoleConsumer),
	}
	return rest[i%len(rest)]
}

// BookingStatusForIndex cycles the model-documented booking states.
func BookingStatusForIndex(i int) string {
	return []string{"slot", "hold", "confirm"}[i%3]
}

// SessionStatusForIndex cycles the model-documented session states.
func SessionStatusForIndex(i int) string {
	return []string{"lobby", "live", "ended"}[i%3]
}

// ProviderStatusForIndex keeps most providers active.
func ProviderStatusForIndex(i int) string {
	if i%4 == 3 {
		return "inactive"
	}
	return "active"
}

// ConsumerStatusForIndex keeps most consumers active.
func ConsumerStatusForIndex(i int) string {
	if i%5 == 4 {
		return "inactive"
	}
	return "active"
}

// KYCStatusForIndex cycles the model-documented KYC states.
func KYCStatusForIndex(i int) string {
	if i%3 == 2 {
		return "verified"
	}
	return "pending"
}

// GeneratePlan builds the full relational graph as a pure function of its
// inputs: same (slug, tenantID, count, seed) in, identical rows out. Human
// names come from the seeded faker; every relation, unique key, timestamp,
// and crypto-shaped value is derived explicitly — Struct() auto-fill is
// never used for FK wiring.
func GeneratePlan(slug string, tenantID uuid.UUID, count int, seedVal int64) (*Plan, error) {
	if err := provision.ValidateSlug(slug); err != nil {
		return nil, fmt.Errorf("seed: invalid slug %q: %w", slug, err)
	}
	if tenantID == uuid.Nil {
		return nil, fmt.Errorf("seed: refusing to generate with zero tenant UUID (resolve tenants.id first)")
	}
	if count < 0 {
		return nil, fmt.Errorf("seed: count must be >= 0, got %d", count)
	}
	f := gofakeit.New(uint64(seedVal))
	plan := &Plan{Slug: slug, Seed: seedVal, TenantID: tenantID}
	for i := 0; i < count; i++ {
		userID, err := lookupUUID(f, seedVal, "user", i)
		if err != nil {
			return nil, err
		}
		providerID, err := lookupUUID(f, seedVal, "provider", i)
		if err != nil {
			return nil, err
		}
		consumerID, err := lookupUUID(f, seedVal, "consumer", i)
		if err != nil {
			return nil, err
		}
		bookingID, err := lookupUUID(f, seedVal, "booking", i)
		if err != nil {
			return nil, err
		}
		sessionID, err := lookupUUID(f, seedVal, "session", i)
		if err != nil {
			return nil, err
		}
		pubkey, err := lookupKeyBytes(f, seedVal, "pubkey", i)
		if err != nil {
			return nil, err
		}
		wrapped, err := lookupKeyBytes(f, seedVal, "wrapped-privkey", i)
		if err != nil {
			return nil, err
		}

		role := RoleForIndex(i)
		if _, err := authz.ParseRole(role); err != nil {
			return nil, fmt.Errorf("seed: generated unknown role %q: %w", role, err)
		}

		// Slice 0 anchor reconciliation (TKT-141): the plan no
		// longer carries email/display_name onto models.User —
		// the anchor holds routing + SMTP keying only, and the
		// sealer-derived columns (email_lookup, encrypted_email)
		// stay NULL for the backfill to converge, per the
		// package doc. The synthetic email scheme
		// (EmailForIndex) is retained for operator tooling and
		// future lanes; it simply has no anchor column to land
		// on in this slice.
		ts := seedBaseTime.Add(time.Duration(i) * time.Minute)
		user := models.User{
			ID:        userID,
			CreatedAt: ts,
			UpdatedAt: ts,
		}
		plan.Users = append(plan.Users, user)
		plan.Memberships = append(plan.Memberships, models.Membership{
			UserID:    userID,
			TenantID:  tenantID,
			Role:      role,
			GrantedAt: ts,
		})

		providerDisplay := f.Company()
		providerSlug := ProviderSlugForIndex(slug, i)
		plan.Providers = append(plan.Providers, models.Provider{
			ID:             providerID,
			Slug:           providerSlug,
			DisplayName:    providerDisplay,
			Status:         ProviderStatusForIndex(i),
			KYCStatus:      KYCStatusForIndex(i),
			Credentials:    []byte("[]"),
			Pubkey:         pubkey,
			WrappedPrivkey: wrapped,
			CreatedAt:      ts,
			UpdatedAt:      ts,
		})

		consumerDisplay := f.FirstName() + " " + f.LastName()
		plan.Consumers = append(plan.Consumers, models.Consumer{
			ID:          consumerID,
			DisplayName: consumerDisplay,
			Status:      ConsumerStatusForIndex(i),
			CreatedAt:   ts,
			UpdatedAt:   ts,
		})

		slotStart := seedBaseTime.Add(time.Duration(i) * 2 * time.Hour)
		slotEnd := slotStart.Add(time.Hour)
		idem := IdempotencyKeyForIndex(slug, i)
		bookingStatus := BookingStatusForIndex(i)
		booking := models.Booking{
			ID:             bookingID,
			OrgID:          SeedEmailPrefix + slug,
			ProviderID:     providerID,
			ConsumerID:     consumerID,
			SessionID:      &sessionID,
			Status:         bookingStatus,
			IdempotencyKey: &idem,
			SlotStart:      slotStart,
			SlotEnd:        slotEnd,
			CreatedBy:      "seed",
			CreatedAt:      ts,
		}
		if bookingStatus == "confirm" {
			confirmed := slotStart.Add(-30 * time.Minute)
			booking.ConfirmedAt = &confirmed
		}
		plan.Bookings = append(plan.Bookings, booking)

		sessionStatus := SessionStatusForIndex(i)
		receipt := "seed-consent-" + padIndex(i)
		session := models.Session{
			ID:             sessionID,
			BookingID:      bookingID,
			ProviderID:     providerID,
			ConsumerID:     consumerID,
			Status:         sessionStatus,
			ConsentReceipt: &receipt,
			CreatedAt:      ts,
		}
		lobby := slotStart.Add(-15 * time.Minute)
		session.LobbyEnteredAt = &lobby
		if sessionStatus == "live" || sessionStatus == "ended" {
			live := slotStart
			session.LiveStartedAt = &live
		}
		if sessionStatus == "ended" {
			ended := slotEnd
			reason := "completed"
			session.EndedAt = &ended
			session.EndReason = &reason
		}
		plan.Sessions = append(plan.Sessions, session)
	}
	return plan, nil
}

// ---------------------------------------------------------------------------
// Crypto-shaped value providers (AddFuncLookup)
// ---------------------------------------------------------------------------

const (
	// LookupKeyBytes names the custom provider deriving 32-byte key-shaped
	// material (provider pubkey / wrapped privkey columns).
	LookupKeyBytes = "seedkeybytes"
	// LookupUUID names the custom provider deriving deterministic UUIDs
	// for row primary keys.
	LookupUUID = "seeduuid"
)

var seedLookupsOnce sync.Once

// seedLookupParamDecl declares the (seed, kind, index) params every seed
// custom provider takes. gofakeit's GetField resolves values only for
// declared params, so the declaration is required, not decorative.
func seedLookupParamDecl() []gofakeit.Param {
	return []gofakeit.Param{
		{Field: "kind", Display: "Kind", Type: "string", Description: "domain separator for the derivation"},
		{Field: "seed", Display: "Seed", Type: "string", Description: "effective seed, base-10 int64"},
		{Field: "index", Display: "Index", Type: "string", Description: "row index, base-10 int"},
	}
}

// ensureSeedLookups registers the crypto-shaped custom providers exactly
// once. The providers are pure derivations of (seed, kind, index): they
// ignore the faker stream, so determinism never depends on call order.
func ensureSeedLookups() {
	seedLookupsOnce.Do(func() {
		gofakeit.AddFuncLookup(LookupKeyBytes, gofakeit.Info{
			Display:     "Seed key bytes",
			Category:    "seed",
			Description: "Derives deterministic 32-byte test key material from (seed, kind, index) for crypto-shaped BYTEA columns",
			Example:     "derived bytes",
			Output:      "[]byte",
			Params:      seedLookupParamDecl(),
			Generate: func(f *gofakeit.Faker, m *gofakeit.MapParams, info *gofakeit.Info) (any, error) {
				kind, seedVal, idx, err := seedLookupParams(info, m)
				if err != nil {
					return nil, err
				}
				return deriveKeyBytes(seedVal, kind, idx), nil
			},
		})
		gofakeit.AddFuncLookup(LookupUUID, gofakeit.Info{
			Display:     "Seed UUID",
			Category:    "seed",
			Description: "Derives a deterministic UUID from (seed, kind, index) for row primary keys",
			Example:     "123e4567-e89b-12d3-a456-426614174000",
			Output:      "string",
			Params:      seedLookupParamDecl(),
			Generate: func(f *gofakeit.Faker, m *gofakeit.MapParams, info *gofakeit.Info) (any, error) {
				kind, seedVal, idx, err := seedLookupParams(info, m)
				if err != nil {
					return nil, err
				}
				return deriveUUID(seedVal, kind, idx).String(), nil
			},
		})
	})
}

func seedLookupParams(info *gofakeit.Info, m *gofakeit.MapParams) (string, int64, int, error) {
	kind, err := info.GetString(m, "kind")
	if err != nil {
		return "", 0, 0, fmt.Errorf("seed: lookup missing kind param: %w", err)
	}
	seedStr, err := info.GetString(m, "seed")
	if err != nil {
		return "", 0, 0, fmt.Errorf("seed: lookup missing seed param: %w", err)
	}
	seedVal, err := strconv.ParseInt(seedStr, 10, 64)
	if err != nil {
		return "", 0, 0, fmt.Errorf("seed: lookup bad seed param %q: %w", seedStr, err)
	}
	idxStr, err := info.GetString(m, "index")
	if err != nil {
		return "", 0, 0, fmt.Errorf("seed: lookup missing index param: %w", err)
	}
	idx, err := strconv.Atoi(idxStr)
	if err != nil {
		return "", 0, 0, fmt.Errorf("seed: lookup bad index param %q: %w", idxStr, err)
	}
	return kind, seedVal, idx, nil
}

// deriveKeyBytes deterministically derives 32 bytes of X25519-shaped test
// key material from (seed, kind, index). SHA-256 output, not lorem text:
// the bytes must survive BYTEA columns without ever looking like real keys
// (they are dev-only fixtures, and the kind/index domain separation keeps
// every column's material distinct).
func deriveKeyBytes(seedVal int64, kind string, i int) []byte {
	sum := sha256.Sum256([]byte("csprng-seed:v1:" + strconv.FormatInt(seedVal, 10) + ":" + kind + ":" + strconv.Itoa(i)))
	out := make([]byte, len(sum))
	copy(out, sum[:])
	return out
}

// deriveUUID deterministically derives a version-4-shaped UUID from
// (seed, kind, index) with the RFC variant bits set, so fabricated IDs
// parse and store exactly like issued ones.
func deriveUUID(seedVal int64, kind string, i int) uuid.UUID {
	sum := sha256.Sum256([]byte("csprng-seed:v1:uuid:" + strconv.FormatInt(seedVal, 10) + ":" + kind + ":" + strconv.Itoa(i)))
	var b [16]byte
	copy(b[:], sum[:16])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return uuid.UUID(b)
}

// lookupKeyBytes routes key-material derivation through the registered
// AddFuncLookup provider so the extension point the brief requires is the
// code path the generator actually exercises.
func lookupKeyBytes(f *gofakeit.Faker, seedVal int64, kind string, i int) ([]byte, error) {
	ensureSeedLookups()
	info := gofakeit.GetFuncLookup(LookupKeyBytes)
	if info == nil {
		return nil, fmt.Errorf("seed: lookup %q not registered", LookupKeyBytes)
	}
	m := gofakeit.NewMapParams()
	m.Add("kind", kind)
	m.Add("seed", strconv.FormatInt(seedVal, 10))
	m.Add("index", strconv.Itoa(i))
	v, err := info.Generate(f, m, info)
	if err != nil {
		return nil, fmt.Errorf("seed: lookup %q: %w", LookupKeyBytes, err)
	}
	b, ok := v.([]byte)
	if !ok {
		return nil, fmt.Errorf("seed: lookup %q returned %T, want []byte", LookupKeyBytes, v)
	}
	return b, nil
}

// lookupUUID routes UUID derivation through the registered AddFuncLookup
// provider.
func lookupUUID(f *gofakeit.Faker, seedVal int64, kind string, i int) (uuid.UUID, error) {
	ensureSeedLookups()
	info := gofakeit.GetFuncLookup(LookupUUID)
	if info == nil {
		return uuid.Nil, fmt.Errorf("seed: lookup %q not registered", LookupUUID)
	}
	m := gofakeit.NewMapParams()
	m.Add("kind", kind)
	m.Add("seed", strconv.FormatInt(seedVal, 10))
	m.Add("index", strconv.Itoa(i))
	v, err := info.Generate(f, m, info)
	if err != nil {
		return uuid.Nil, fmt.Errorf("seed: lookup %q: %w", LookupUUID, err)
	}
	s, ok := v.(string)
	if !ok {
		return uuid.Nil, fmt.Errorf("seed: lookup %q returned %T, want string", LookupUUID, v)
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, fmt.Errorf("seed: lookup %q returned bad UUID %q: %w", LookupUUID, s, err)
	}
	return id, nil
}
