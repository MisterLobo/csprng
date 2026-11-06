package availability

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/csprng/core/internal/bookingconfig"
	"github.com/uptrace/bun"
)

// Caller is the tenant-scoped actor used by the availability query
// surface. It aliases bookingconfig.Caller deliberately: the booking
// config reader guard and the query handler must agree on the meaning
// of Kid, ProviderID, OrgID, and the role vocabulary. In particular,
// Kid is the authenticated TenantContext.TenantID, never the JWT
// signing-key id from authz.Claims.Kid.
type Caller = bookingconfig.Caller

// Role aliases keep the query package's public vocabulary readable
// without introducing a second role enum.
type Role = bookingconfig.Role

const (
	RoleConsumer      = bookingconfig.RoleConsumer
	RoleProvider      = bookingconfig.RoleProvider
	RoleOrgAdmin      = bookingconfig.RoleOrgAdmin
	RolePlatformAdmin = bookingconfig.RolePlatformAdmin
)

// Query limits are normative TKT-147 values. They remain explicitly
// proposed pending product confirmation; this slice does not retune
// them through an environment variable or an implicit default.
const (
	MaxWindowDays   = 30
	DefaultPageSize = 50
	MaxPageSize     = 100

	ConsumerSustainedLimit = int64(60)
	ConsumerBurstLimit     = int64(15)
	OwnerSustainedLimit    = int64(120)
	OwnerBurstLimit        = int64(30)
)

// Window durations for the two proposed fixed-window tiers. The
// sustained counter is always required; a distinct burst counter is
// optional because the currently landed Valkey adapter exposes one
// identity key family (see the TKT-153 port-tension decision).
const (
	SustainedWindow = time.Minute
	BurstWindow     = 10 * time.Second
	// RetryAfterSeconds is a conservative fixed backoff, not a
	// fabricated window-reset timestamp. The frozen Counter port does
	// not expose reset/TTL metadata.
	RetryAfterSeconds = 60
	// AtLimitP95Budget is a hermetic evidence budget, not a production
	// SLO. It covers handler work with a healthy limiter backend.
	AtLimitP95Budget = 50 * time.Millisecond
)

// Provider is the opaque provider target resolved by the store. The
// availability tables carry provider_id as TEXT while Provider.ID is
// UUID in the current model; the query path never parses or casts
// Provider.ID. The store is responsible for preserving the caller's
// opaque identifier and supplying the tenant/org facts needed for
// authorization.
type Provider struct {
	ID                  string
	Kid                 string
	OrgID               string
	Timezone            string
	SlotDurationMinutes int
}

// Block is the weekly availability input used by the slot generator.
type Block struct {
	ID            string
	ProviderID    string
	Name          string
	DayOfWeek     int
	StartLocal    string
	EndLocal      string
	Timezone      string
	BufferMinutes int
	IsActive      bool
}

// Override is an ad-hoc availability row. Reason is provider-private;
// it is shaped only for a privileged reader and stripped before a
// consumer response is serialized.
type Override struct {
	ID         string
	ProviderID string
	StartDate  string
	EndDate    string
	StartLocal *string
	EndLocal   *string
	Timezone   string
	IsBlocking bool
	Reason     *string
}

// BookingMarker is the read-side conflict marker for a generated slot.
// The current schema has no separate slots table, so the store may
// derive this value from the authoritative booking rows. Status is
// opaque to the query generator; only the non-bookable classification
// matters for consumer shaping.
type BookingMarker struct {
	ProviderID string
	Start      time.Time
	End        time.Time
	Status     string
	HoldID     string
}

// Schedule is the bounded input for one provider/window query.
//
// The Provider metadata and the schedule rows in one value are the
// authoritative read snapshot used by the query service. A
// ScheduleSnapshotStore also resolves privileged caller ownership in
// that same transaction. Store implementations that read PostgreSQL
// must obtain all three in one repeatable-read transaction; callers must
// authorize against the returned value and must not replace Provider or
// caller identity with metadata from an earlier lookup.
type Schedule struct {
	Provider  Provider
	Blocks    []Block
	Overrides []Override
	Bookings  []BookingMarker
}

// OverrideRecord is a direct row read result. The provider metadata is
// included so the direct reader guard can enforce same-kid and the
// providers.org_id join rule without trusting request data.
type OverrideRecord struct {
	Override Override
	Provider Provider
}

// BlockRecord is the optional direct block-row read result. It is kept
// separate from Store so existing query fakes that only need the slot
// view do not have to grow an unrelated method.
type BlockRecord struct {
	Block    Block
	Provider Provider
}

// BlockReader is the optional direct block-row port. QueryService uses
// the same bookingconfig reader guard for blocks and overrides.
type BlockReader interface {
	ReadBlock(ctx context.Context, blockID string) (BlockRecord, error)
}

// Store is the narrow read/query port. Implementations must return
// ErrProviderNotFound for a missing target and ErrStoreUnavailable for
// a backend failure; callers must not turn a backend failure into an
// empty successful result. LoadSchedule's Provider and its schedule
// rows are one authoritative snapshot: implementations backed by a
// mutable database must read them in one repeatable-read transaction.
// QueryService uses ScheduleSnapshotStore when caller ownership must
// share that read.
type Store interface {
	ResolveProvider(ctx context.Context, providerID string) (Provider, error)
	LoadSchedule(ctx context.Context, providerID string, start, end time.Time) (Schedule, error)
	ReadOverride(ctx context.Context, overrideID string) (OverrideRecord, error)
}

// Identity is server-derived ownership context for a caller. It is
// intentionally not accepted from query parameters or request bodies.
type Identity struct {
	ProviderID string
	OrgID      string
}

// IdentityResolver derives provider/org ownership from authenticated
// server-side membership data. A nil resolver is a fail-closed
// configuration for privileged provider/org-admin views; consumers and
// platform admins do not need ownership fields to browse.
type IdentityResolver interface {
	Resolve(ctx context.Context, kid, sub string) (Identity, error)
}

// SnapshotIdentityResolver is the database-aware form used by a
// ScheduleSnapshotStore. The transaction is passed explicitly so a
// membership/ownership lookup can use the same PostgreSQL transaction
// (and therefore the same REPEATABLE READ snapshot) as the provider and
// schedule rows. A resolver that only implements IdentityResolver is
// intentionally not sufficient for a production BunStore: calling it
// through a second connection would recreate the authorization TOCTOU
// this seam is meant to close.
type SnapshotIdentityResolver interface {
	IdentityResolver
	ResolveInSnapshot(ctx context.Context, tx bun.Tx, kid, sub string) (Identity, error)
}

// ScheduleSnapshotStore is the query/read seam that resolves privileged
// caller ownership and loads the provider schedule in one store snapshot.
// Implementations must invoke the resolver before returning the schedule
// while their read transaction is still open. The returned caller is the
// identity that must be passed to authorization; callers must not combine
// it with metadata from a different read.
type ScheduleSnapshotStore interface {
	LoadScheduleWithCaller(ctx context.Context, providerID string, start, end time.Time, caller Caller, resolver IdentityResolver) (Schedule, Caller, error)
}

// OverrideSnapshotStore is the direct-row equivalent of
// ScheduleSnapshotStore. It keeps the same ownership snapshot contract
// for management-row reads instead of leaving a second TOCTOU path.
type OverrideSnapshotStore interface {
	ReadOverrideWithCaller(ctx context.Context, overrideID string, caller Caller, resolver IdentityResolver) (OverrideRecord, Caller, error)
}

// BlockSnapshotStore is the direct-row equivalent for weekly blocks.
type BlockSnapshotStore interface {
	ReadBlockWithCaller(ctx context.Context, blockID string, caller Caller, resolver IdentityResolver) (BlockRecord, Caller, error)
}

// MapIdentityResolver is a small injectable resolver for hermetic
// handler/service tests. The map key is tenant+subject; production
// wiring should provide a database-backed implementation instead.
type MapIdentityResolver map[string]Identity

// Resolve implements IdentityResolver.
func (m MapIdentityResolver) Resolve(ctx context.Context, kid, sub string) (Identity, error) {
	if m == nil {
		return Identity{}, errors.New("availability: identity resolver unavailable")
	}
	identity, ok := m[kid+"\x00"+sub]
	if !ok {
		return Identity{}, errors.New("availability: caller ownership unavailable")
	}
	return identity, nil
}

// ResolveInSnapshot makes the hermetic map resolver usable by the same
// snapshot seam as a database resolver. The map has no transaction of its
// own, so the transaction argument is intentionally ignored.
func (m MapIdentityResolver) ResolveInSnapshot(ctx context.Context, _ bun.Tx, kid, sub string) (Identity, error) {
	return m.Resolve(ctx, kid, sub)
}

// Sentinel errors used by stores and the query service.
var (
	ErrProviderNotFound            = errors.New("availability: provider not found")
	ErrOverrideNotFound            = errors.New("availability: override not found")
	ErrBlockNotFound               = errors.New("availability: block not found")
	ErrSettingsNotFound            = errors.New("availability: provider settings not found")
	ErrStoreUnavailable            = errors.New("availability: store unavailable")
	ErrScheduleTooLarge            = errors.New("availability: schedule input exceeds row cap")
	ErrSnapshotIdentityUnavailable = errors.New("availability: snapshot identity resolver unavailable")
)

// ValidationError marks a write rejected by a domain validator
// (ValidateBlock / ValidateAvailabilityBlock / CheckWriteScope).
// Callers map it to a client error (INVALID_ARGUMENT), never INTERNAL.
type ValidationError struct {
	Msg string
}

func (e *ValidationError) Error() string { return "availability: invalid write: " + e.Msg }

// IsValidationError reports whether err is a validator rejection.
func IsValidationError(err error) bool {
	var ve *ValidationError
	return errors.As(err, &ve)
}

func validationErrorf(format string, args ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, args...)}
}

// Settings is the provider-settings write/read value (TKT-293b).
// ProviderID is server-derived (subject-binding); it is never taken
// from a request body.
type Settings struct {
	ProviderID                   string
	SlotDurationMinutes          int
	BookingPendingTimeoutMinutes int
	ConfirmationTimeoutHours     int
	Timezone                     string
}

// BlockWriter is the availability-block write port (TKT-293b). Every
// method runs inside the tenant handle, calls ValidateBlock and
// CheckWriteScope before writing, and returns a typed error the
// service maps to a gRPC status: *ValidationError (client error),
// ErrBlockNotFound (generic miss), ErrCrossTenantWrite (denied),
// ErrStoreUnavailable (backend failure). slotDurationMinutes is the
// provider's configured slot duration the block window must divide.
type BlockWriter interface {
	InsertBlock(ctx context.Context, callerTenant string, block Block, slotDurationMinutes int) (Block, error)
	UpdateBlock(ctx context.Context, callerTenant, providerID string, block Block, slotDurationMinutes int) (Block, error)
	DeleteBlock(ctx context.Context, callerTenant, providerID, blockID string) error
}

// OverrideWriter is the availability-override write port (TKT-293b).
// Same contract as BlockWriter; InsertOverride/UpdateOverride call
// ValidateAvailabilityBlock for the local-time window plus the
// calendar-date and timezone checks.
type OverrideWriter interface {
	InsertOverride(ctx context.Context, callerTenant string, override Override, slotDurationMinutes int) (Override, error)
	UpdateOverride(ctx context.Context, callerTenant, providerID string, override Override, slotDurationMinutes int) (Override, error)
	DeleteOverride(ctx context.Context, callerTenant, providerID, overrideID string) error
}

// SettingsWriter is the provider-settings write port (TKT-293b).
type SettingsWriter interface {
	PutSettings(ctx context.Context, callerTenant string, settings Settings) (Settings, error)
}

// SettingsReader is the provider-settings read port (TKT-293b).
type SettingsReader interface {
	GetSettings(ctx context.Context, providerID string) (Settings, error)
}

// SubjectProviderResolver resolves the caller's provider row by
// subject binding (TKT-293b): WHERE providers.user_id = subject,
// per auth_grpc.go FetchWrappedKeys. A subject with no row is the
// generic miss (ErrProviderNotFound), never an oracle.
type SubjectProviderResolver interface {
	ResolveProviderBySubject(ctx context.Context, subject string) (Provider, error)
}

// resolveCallerInSnapshot applies the server-derived ownership fields only
// after the caller has been authenticated. The resolver is invoked while
// tx is open; the BunStore implementation requires the explicit
// SnapshotIdentityResolver contract so a database-backed resolver cannot
// accidentally escape to a second snapshot. A nil tx is used only by the
// hermetic MemoryStore, where the store lock supplies the equivalent
// single-read boundary.
func resolveCallerInSnapshot(ctx context.Context, tx bun.Tx, caller Caller, resolver IdentityResolver) (Caller, error) {
	if !caller.Authenticated {
		return caller, errors.New("availability: unauthenticated caller")
	}
	if caller.Role != bookingconfig.RoleProvider && caller.Role != bookingconfig.RoleOrgAdmin {
		return caller, nil
	}
	if resolver == nil {
		return caller, ErrSnapshotIdentityUnavailable
	}
	var (
		identity Identity
		err      error
	)
	if tx.Tx == nil {
		// The memory fake has no SQL transaction. Its caller is invoked
		// while the provider map read lock is held, which is the strongest
		// equivalent available for that test seam.
		identity, err = resolver.Resolve(ctx, caller.Kid, caller.UserID)
	} else if snapshotResolver, ok := resolver.(SnapshotIdentityResolver); ok {
		identity, err = snapshotResolver.ResolveInSnapshot(ctx, tx, caller.Kid, caller.UserID)
	} else {
		err = ErrSnapshotIdentityUnavailable
	}
	if err != nil {
		return caller, fmt.Errorf("%w: %v", ErrSnapshotIdentityUnavailable, err)
	}
	caller.ProviderID = identity.ProviderID
	caller.OrgID = identity.OrgID
	return caller, nil
}

// AuditEvent is the narrow event shape emitted by the query surface.
// ActorID and Kid are fingerprints (never raw subject or tenant
// identifiers) by the time an event reaches a sink. TenantID is the
// separately constrained routing key required by the platform outbox;
// it is not an actor identity and is never serialized into a response.
// The signed audit adapter is owned by the audit-emitter slice; this
// package only guarantees that emission is delegated to an
// asynchronous/sampled sink rather than performed inline.
type AuditEvent struct {
	Action       string
	ActorID      string
	Role         string
	ResourceType string
	ResourceID   string
	Reason       string
	Status       int
	Outcome      string
	Kid          string
	// TenantID is a routing-only opaque tenant key used by the platform
	// audit adapter. It is kept separate from Kid (the PII-free scope
	// fingerprint) and is never serialized into a client response.
	TenantID string
	IPHash   string
	// Vertical is the tenancy's RESOLVED vertical (TKT-103d §5).
	Vertical string
	// RequirementKeys are the tenancy's resolved requirement keys
	// demanded of the applicant (TKT-103d §5); empty for an
	// unregulated tenancy.
	RequirementKeys []string
	// ReleaseReason is the reason from policy.ReleaseDecision
	// (TKT-103d §5).
	ReleaseReason string
}

// AuditSink receives query hits and authorization denials. Production
// wiring should pass an AsyncAuditSink; a synchronous implementation is
// retained for focused unit tests only.
type AuditSink interface {
	Record(AuditEvent)
}

// NopAuditSink is an explicit test-only disabled sink. Production
// construction rejects it (including an async wrapper around it); a service
// with no durable audit dependency fails closed rather than silently
// pretending that security events were emitted.
type NopAuditSink struct{}

// Record implements AuditSink.
func (NopAuditSink) Record(AuditEvent) {}

// RateLimitMetrics receives an approximation signal when a counter
// unexpectedly returns to one after having been higher. Valkey's LRU
// eviction can reset a fixed-window counter; the port cannot identify
// eviction directly, so this is explicitly an observation, not proof.
type RateLimitMetrics interface {
	ObserveCounterReset()
}

// NopRateLimitMetrics discards reset observations.
type NopRateLimitMetrics struct{}

// ObserveCounterReset implements RateLimitMetrics.
func (NopRateLimitMetrics) ObserveCounterReset() {}

// QueryRequest is the boundary input after raw query-key/body
// validation but before provider-timezone window validation.
type QueryRequest struct {
	ProviderID    string
	StartDate     string
	EndDate       string
	Cursor        string
	CursorSet     bool
	PageSize      int
	PageSizeSet   bool
	PageSizeError string
}

// ValidatedQuery is the canonical, provider-timezone window used by
// slot generation and cursor binding.
type ValidatedQuery struct {
	ProviderID     string
	Start          time.Time
	End            time.Time
	StartDate      string
	EndDate        string
	PageSize       int
	Offset         int
	WindowAdjusted bool
}

// Slot is the internal generated-slot representation. Consumers never
// receive this struct directly; query response shaping emits the exact
// three-key consumer view.
type Slot struct {
	ProviderID string
	Start      time.Time
	End        time.Time
	Status     string
	Bookable   bool
	HoldID     string
	Name       string
	IsBlocking bool
	Reason     *string
}

// BookableSlot is the CONSUMER view of one bookable slot: its two
// instants and NOTHING else.
//
// It deliberately carries no HoldID, no Name, no Reason, no Status and
// no IsBlocking — a booked slot's instants would expose another
// consumer's booking, and a provider's private console label is not the
// consumer's business. The consumer key allowlist therefore has exactly
// ONE owner: this struct.
//
// Start is the slot's INCLUSIVE start instant and End its EXCLUSIVE end
// instant (half-open [Start, End)). Both are UTC.
type BookableSlot struct {
	Start time.Time
	End   time.Time
}

// ShapeBookableSlots projects internal slots onto the consumer view.
//
// A NON-BOOKABLE slot is DROPPED, never marked: the flag does not
// un-leak the instants, and the leak is the slot's existence and time.
// The result is ordered EARLIEST FIRST, so the wire contract's ordering
// does not depend on the generator's ordering.
//
// The projection is total and never fails: an empty input yields an
// empty (non-nil) slice, and a slot whose instants are zero-valued is
// still projected — it was generated, so it is the consumer's business.
func ShapeBookableSlots(slots []Slot) []BookableSlot {
	bookable := make([]BookableSlot, 0, len(slots))
	for _, slot := range slots {
		if !slot.Bookable {
			continue
		}
		bookable = append(bookable, BookableSlot{
			Start: slot.Start.UTC(),
			End:   slot.End.UTC(),
		})
	}
	sort.Slice(bookable, func(i, j int) bool {
		if bookable[i].Start.Equal(bookable[j].Start) {
			return bookable[i].End.Before(bookable[j].End)
		}
		return bookable[i].Start.Before(bookable[j].Start)
	})
	return bookable
}

// QueryResponse is the JSON-ready response contract. Slots are maps so
// the privileged and consumer key allowlists are explicit at the
// serialization boundary.
type QueryResponse struct {
	ProviderID     string           `json:"provider_id"`
	Slots          []map[string]any `json:"slots"`
	NextCursor     string           `json:"next_cursor,omitempty"`
	WindowAdjusted bool             `json:"window_adjusted"`
}

// APIError is the safe JSON error envelope used by the HTTP adapter.
// Internal causes are retained for logs/tests but never serialized.
type APIError struct {
	Status     int
	Code       string
	Message    string
	RetryAfter int
	Denial     *bookingconfig.DenialEvent
	AuditRead  bool
	Cause      error
}

// Error implements error.
func (e *APIError) Error() string {
	if e == nil {
		return "availability: <nil>"
	}
	return e.Code + ": " + e.Message
}

// Unwrap exposes the internal cause to errors.Is/As without putting it
// on the wire.
func (e *APIError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func newAPIError(status int, code, message string) *APIError {
	return &APIError{Status: status, Code: code, Message: message}
}
