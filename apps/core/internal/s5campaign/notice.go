package s5campaign

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
)

// --- the notice surface: tenancy-silent by construction --------------

// Notice is one campaign notice. Its To is the anchor's contact key and
// its subject and body are rendered by noticeFor — never by a caller,
// so no caller can smuggle a tenancy name into a message.
type Notice struct {
	To      string
	Subject string
	Body    string
	// Attempt is the cadence position (0-based: T+0, T+7, T+14). It is
	// NOT rendered into the message: differentiated wording is itself a
	// disclosure ("you have been chased" tells a recipient they are
	// being chased, which is the ADR-025 §2 class).
	Attempt int
}

// Notifier delivers a notice. Production wires the existing email seam
// (TKT-099); the rehearsal captures into a slice.
type Notifier interface {
	Notify(ctx context.Context, n Notice) error
}

// noticeSubject and noticeBody are the campaign's whole message
// vocabulary.
//
// The subject and body name NO tenancy, carry NO tenancy count, hold NO
// per-tenant link, and make NO claim about the recipient's access. A
// tenancy-naming sentence is a sentence whose truth differs per tenancy,
// so a holder can use it to infer which tenancies the campaign is
// acting on; a link carrying a slug is a tenancy name in a different
// encoding; "your access ends" is false, since ADR-025 §4 leaves
// self-serve enrollment open indefinitely.
//
// The cost is named rather than hidden: a tenancy-silent notice is not
// actionable without the recipient already knowing where their door is.
// That is the deliberate payment for the property — the recipient is in
// scope for ADR-025 §2, and the campaign must not become the oracle
// that tells them they hold more than one tenancy.
const (
	noticeSubject = "An action is waiting for your account"
	noticeBody    = "There is an action waiting for your account.\n\n" +
		"If you have an account with us, sign in as you normally would to continue.\n" +
		"If you do not, you can ignore this message — nothing has changed and no\n" +
		"action is required.\n"
)

// noticeFor renders the one message shape the campaign is allowed to
// send. attempt is deliberately unused in the output: the cadence is a
// campaign-side fact, and rendering it would differentiate messages.
func noticeFor(to string, attempt int) Notice {
	return Notice{To: to, Subject: noticeSubject, Body: noticeBody, Attempt: attempt}
}

// --- the per-anchor suppression bit ----------------------------------

// Suppressor is the per-anchor, per-window TTL bit the cadence ruling
// requires. It is the load-bearing part of the unlinkability property,
// and it is load-bearing because of what it FORBIDS rather than what it
// allows.
//
// Contact is tenant-local roster plus anchor email, so the same human
// cut in two tenancies would receive two tenancy-silent notices — and
// two notices at one address tell that human they hold more than one
// tenancy. That is the campaign becoming the oracle, and no amount of
// generic wording repairs it: the COUNT is the disclosure. The campaign
// cannot dedupe inside one tenancy either, because it cannot know which
// addresses recur across tenancies without the map ADR-025 §8 forbids.
// The only tenant-blind key it already holds is the anchor row itself,
// which ADR-025 §6 exists for.
//
// Why the bit is NOT a correlator: it answers "was this anchor
// contacted during window W" and nothing more — no tenancy, no count,
// no ordering, no per-tenant record. Multiplicity is destroyed at WRITE
// time (one bit per anchor, overwritten, never counted), so no quantity
// of reads recovers a tenancy set.
//
// SCOPE — the bit is per CAMPAIGN window, not per tenancy, and this is
// the part that is easy to get wrong. The campaign runs one tenancy at a
// time and each tenancy's window closes before the next opens, so a bit
// released at each tenancy's close would hand the second tenancy a
// notice for an anchor the first tenancy already contacted — which is
// the disclosure, not a cleanup. The bit lives until the CAMPAIGN's
// close. The ticket prices that explicitly: a member cut in two
// tenancies gets no nudge in the second and depends on ADR-025 §4's open
// self-serve door, which is the cost the property is bought with.
//
// The seam is an interface so the store class stays swappable between
// memory and Valkey (ADR-025 §7's ephemeral class) without the driver
// learning which it has.
type Suppressor interface {
	// Claim reports whether this anchor was already contacted inside
	// this campaign window. The first claim in a window returns false
	// and sets the bit; every later claim for the same anchor returns
	// true. Implementations MUST key on the anchor alone.
	Claim(ctx context.Context, anchorID uuid.UUID, now time.Time) (bool, error)

	// Release destroys the bit. Called at the window's close: the
	// ruling makes the bit per-campaign-WINDOW, so a lifetime bit would
	// silently make every later migration unable to reach anyone.
	Release(ctx context.Context, anchorID uuid.UUID) error
}

// SuppressionGrace is the tail added to the window when a bit's TTL is
// set: the window plus a grace period.
//
// The grace covers a window whose close was interrupted — a process
// that died before releasing its bits must not hand the next campaign a
// stale claim. It is deliberately short: a bit that outlives its
// campaign by a margin an operator could mistake for a new one would
// reach nobody, which is the failure mode a LIFETIME suppressor was
// rejected for in the first place.
const SuppressionGrace = 7 * 24 * time.Hour

// MemorySuppressor is the in-process instance of ADR-025 §7's
// ephemeral store class: memory with a TTL, never a durable table,
// never a log. It is safe for concurrent use.
//
// One entry per anchor, valued by expiry instant. There is deliberately
// no counter and no per-tenant breakdown to add: a count of notices per
// anchor would be exactly the multiplicity the bit exists to destroy.
type MemorySuppressor struct {
	mu     sync.Mutex
	window time.Duration
	grace  time.Duration
	bits   map[uuid.UUID]time.Time
}

// NewMemorySuppressor returns a suppressor whose bits expire window+grace
// after the claim. The grace tail covers a window whose close was
// interrupted, without letting a bit outlive the campaign by a margin
// an operator could mistake for a new campaign.
func NewMemorySuppressor(window, grace time.Duration) *MemorySuppressor {
	return &MemorySuppressor{
		window: window,
		grace:  grace,
		bits:   make(map[uuid.UUID]time.Time),
	}
}

// Claim implements Suppressor.
func (m *MemorySuppressor) Claim(_ context.Context, anchorID uuid.UUID, now time.Time) (bool, error) {
	if anchorID == uuid.Nil {
		return false, fmt.Errorf("s5campaign: suppression bit requested for a nil anchor")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if exp, ok := m.bits[anchorID]; ok && now.Before(exp) {
		return true, nil
	}
	m.bits[anchorID] = now.Add(m.window + m.grace)
	return false, nil
}

// Release implements Suppressor.
func (m *MemorySuppressor) Release(_ context.Context, anchorID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.bits, anchorID)
	return nil
}

// Bits reports how many suppression bits the store currently holds.
//
// It exists for the cadence negative: the property "multiplicity is
// destroyed at write" is only checkable if the store's occupancy is
// inspectable, and the check has to be an occupancy check (one entry
// per anchor no matter how many claims) rather than a counter read.
// Test-only by intent; production has no use for it and the driver
// never calls it.
func (m *MemorySuppressor) Bits() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.bits)
}

// BitExpiry reports the expiry instant recorded for one anchor. It
// exists so the negative can prove the stored value carries no tenancy,
// no count and no ordering — the bit is a deadline, nothing else.
func (m *MemorySuppressor) BitExpiry(anchorID uuid.UUID) (time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	exp, ok := m.bits[anchorID]
	return exp, ok
}

// RecordingNotifier captures notices for the rehearsal's unlinkability
// negatives. It is a test seam, deliberately exported so the negatives
// exercise the real driver rather than a parallel implementation.
type RecordingNotifier struct {
	mu      sync.Mutex
	Sent    []Notice
	Refused error
}

// Notify implements Notifier.
func (r *RecordingNotifier) Notify(_ context.Context, n Notice) error {
	if r.Refused != nil {
		return r.Refused
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Sent = append(r.Sent, n)
	return nil
}

// SentTo returns every notice delivered to one address, in order. The
// unlinkability negative reads this: two notices at ONE address inside
// one window is the disclosure, and the count is the disclosure.
func (r *RecordingNotifier) SentTo(address string) []Notice {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Notice
	for _, n := range r.Sent {
		if n.To == address {
			out = append(out, n)
		}
	}
	return out
}
