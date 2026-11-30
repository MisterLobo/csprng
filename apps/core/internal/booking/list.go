package booking

import (
	"context"
	"encoding/base64"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/uptrace/bun"
)

// TKT-307a: consumer-scoped bookings list.
//
// Ordering is pinned: slot_start DESC, id ASC (deterministic,
// cursor-stable). The cursor is opaque and encodes the (slot_start, id)
// of the last row of the previous page; an empty cursor reads from the
// head. slot_start is the DB column; slot_start_utc is wire-only.

// List page-size bounds (TKT-307a): default 50, maximum 100. Oversized
// values are clamped, never an error.
const (
	listDefaultPageSize = 50
	listMaxPageSize     = 100
)

// ListInput is the list request. Cursor is opaque; PageSize is clamped
// by Service.List (default 50 / max 100). No tenant/consumer field: scope
// is server-derived from the authenticated Caller.
type ListInput struct {
	Cursor   string
	PageSize int
}

func clampListPageSize(n int) int {
	if n <= 0 {
		return listDefaultPageSize
	}
	if n > listMaxPageSize {
		return listMaxPageSize
	}
	return n
}

// encodeListCursor builds the opaque cursor for a page's last row.
func encodeListCursor(r Record) string {
	raw := r.SlotStart.UTC().Format(time.RFC3339Nano) + "|" + r.ID
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeListCursor parses an opaque cursor back into (slot_start, id).
// A malformed cursor is not ok: the store returns an error rather than
// guessing a position in the caller's list.
func decodeListCursor(cursor string) (time.Time, string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(cursor))
	if err != nil {
		return time.Time{}, "", false
	}
	parts := strings.SplitN(string(raw), "|", 2)
	if len(parts) != 2 || parts[1] == "" {
		return time.Time{}, "", false
	}
	at, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, "", false
	}
	return at.UTC(), parts[1], true
}

// afterListCursor reports whether r sorts strictly after the cursor
// position under slot_start DESC, id ASC.
func afterListCursor(r Record, at time.Time, id string) bool {
	if !r.SlotStart.Equal(at) {
		return r.SlotStart.Before(at)
	}
	return r.ID > id
}

// sortListRecords orders rows slot_start DESC, id ASC.
func sortListRecords(rows []Record) {
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].SlotStart.Equal(rows[j].SlotStart) {
			return rows[i].SlotStart.After(rows[j].SlotStart)
		}
		return rows[i].ID < rows[j].ID
	})
}

// isCSideListRole reports whether role is one of the C-side actors served by
// the unified bookings list (2026-11-23 ruling). Independent resolves to
// RoleProvider via RoleFromAuthz — ADR-004a's C-side audience — so both
// provider-shaped actors are covered by RoleProvider. B-side roles (org
// admin, platform admin) and unknown roles are not C-side and stay denied.
func isCSideListRole(role Role) bool {
	switch role {
	case RoleConsumer, RoleProvider:
		return true
	default:
		return false
	}
}

// List implements the C-side-scoped list read (TKT-307a, widened 2026-11-23).
//
// Order: nil store → unavailable; baseDeny (unauthenticated → 401 path,
// same as Get); read-audit precondition (D30e) before the store call;
// C-side role gate (consumer and provider only; independent arrives as
// the provider role via RoleFromAuthz); own-data store call with the
// server-derived kid + ConsumerID (consumer) or ProviderID (provider and
// independent); every row passes AuthorizeRead and renders via viewOf.
// An empty own-data id yields an empty list, never an unscoped scan.
func (s *Service) List(ctx context.Context, c Caller, in ListInput) ([]View, string, *APIError) {
	if s == nil || s.store == nil {
		return nil, "", unavailable()
	}
	if d, done := baseDeny(c, ActionReadDenied, "bookings-list"); done {
		return nil, "", s.denied(d)
	}
	if s.readAuditPrecondition != nil {
		ok, err := s.readAuditPrecondition(ctx)
		if !ok || err != nil {
			return nil, "", unavailable()
		}
	}
	if !isCSideListRole(c.Role) {
		dec := deny(c, CodeForbiddenRole, "role-denied",
			"this role may not list bookings", ActionReadDenied, "bookings-list")
		return nil, "", s.denied(dec)
	}
	limit := clampListPageSize(in.PageSize)
	var rows []Record
	var next string
	var err error
	if c.Role == RoleProvider {
		// Provider and independent share the provider booking role and the
		// ProviderID scope; the tenant schema (kid) is applied by the store.
		if c.ProviderID == "" {
			return []View{}, "", nil
		}
		rows, next, err = s.store.ListByProvider(ctx, c.Kid, c.ProviderID, in.Cursor, limit)
	} else {
		if c.ConsumerID == "" {
			return []View{}, "", nil
		}
		rows, next, err = s.store.ListByConsumer(ctx, c.Kid, c.ConsumerID, in.Cursor, limit)
	}
	if err != nil {
		return nil, "", storeError(err)
	}
	views := make([]View, 0, len(rows))
	for _, rec := range rows {
		dec := AuthorizeRead(c, rec)
		deny, denyErr := requireDecision(dec)
		if denyErr != nil {
			return nil, "", internalInvariant(denyErr)
		}
		if deny != nil {
			return nil, "", s.denied(dec)
		}
		views = append(views, viewOf(rec, c))
	}
	return views, next, nil
}

// ListByConsumer implements Store on the memory fake: same (kid,
// consumer_id) scope + ordering + cursor semantics as the durable
// adapter, fetching limit+1 to decide next_cursor.
func (s *MemoryStore) ListByConsumer(_ context.Context, kid, consumerID string, cursor string, limit int) ([]Record, string, error) {
	if s == nil {
		return nil, "", ErrNotFound
	}
	limit = clampListPageSize(limit)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return nil, "", s.err
	}
	var at time.Time
	var afterID string
	if strings.TrimSpace(cursor) != "" {
		var ok bool
		at, afterID, ok = decodeListCursor(cursor)
		if !ok {
			return nil, "", errors.New("booking: invalid list cursor")
		}
	}
	var rows []Record
	for _, rec := range s.rows {
		if rec.Kid != kid || rec.ConsumerID != consumerID {
			continue
		}
		rows = append(rows, rec)
	}
	sortListRecords(rows)
	if strings.TrimSpace(cursor) != "" {
		filtered := rows[:0]
		for _, rec := range rows {
			if afterListCursor(rec, at, afterID) {
				filtered = append(filtered, rec)
			}
		}
		rows = filtered
	}
	next := ""
	if len(rows) > limit {
		next = encodeListCursor(rows[limit-1])
		rows = rows[:limit]
	}
	if rows == nil {
		rows = []Record{}
	}
	return rows, next, nil
}

// ListByProvider implements Store on the memory fake: the same (kid,
// provider_id) scope + ordering + cursor semantics as the durable
// adapter, fetching limit+1 to decide next_cursor. Independent callers
// reach this path with the provider booking role and their own ProviderID;
// the kid filter is what keeps one tenant's rows out of another's list.
func (s *MemoryStore) ListByProvider(_ context.Context, kid, providerID string, cursor string, limit int) ([]Record, string, error) {
	if s == nil {
		return nil, "", ErrNotFound
	}
	limit = clampListPageSize(limit)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return nil, "", s.err
	}
	var at time.Time
	var afterID string
	if strings.TrimSpace(cursor) != "" {
		var ok bool
		at, afterID, ok = decodeListCursor(cursor)
		if !ok {
			return nil, "", errors.New("booking: invalid list cursor")
		}
	}
	var rows []Record
	for _, rec := range s.rows {
		if rec.Kid != kid || rec.ProviderID != providerID {
			continue
		}
		rows = append(rows, rec)
	}
	sortListRecords(rows)
	if strings.TrimSpace(cursor) != "" {
		filtered := rows[:0]
		for _, rec := range rows {
			if afterListCursor(rec, at, afterID) {
				filtered = append(filtered, rec)
			}
		}
		rows = filtered
	}
	next := ""
	if len(rows) > limit {
		next = encodeListCursor(rows[limit-1])
		rows = rows[:limit]
	}
	if rows == nil {
		rows = []Record{}
	}
	return rows, next, nil
}

// bookingListByConsumerQuery reads one page of a consumer's bookings.
// Explicit column list, tenant-scoped by withTenant, and
// pinned to the (kid, consumer_id) scope with the cursor predicate
// (slot_start < ? OR (slot_start = ? AND id > ?)).
const bookingListByConsumerQuery = `
	SELECT id, org_id, provider_id, consumer_id, status, slot_start, slot_end,
	       idempotency_key, created_by, created_at, confirmed_at, cancelled_at, cancel_reason,
	       ciphertext_lt, ciphertext_lt_nonce, dh_salt, ephemeral_consumer_pubkey,
	       ephemeral_consumer_wrapped_privkey, ephemeral_consumer_wrapped_privkey_nonce,
	       ciphertext_ephemeral, ciphertext_ephemeral_nonce, envelope_booking_id
	FROM bookings
	WHERE consumer_id = ?
	  AND (slot_start < ? OR (slot_start = ? AND id > ?))
	ORDER BY slot_start DESC, id ASC
	LIMIT ?`

const bookingListHeadQuery = `
	SELECT id, org_id, provider_id, consumer_id, status, slot_start, slot_end,
	       idempotency_key, created_by, created_at, confirmed_at, cancelled_at, cancel_reason,
	       ciphertext_lt, ciphertext_lt_nonce, dh_salt, ephemeral_consumer_pubkey,
	       ephemeral_consumer_wrapped_privkey, ephemeral_consumer_wrapped_privkey_nonce,
	       ciphertext_ephemeral, ciphertext_ephemeral_nonce, envelope_booking_id
	FROM bookings
	WHERE consumer_id = ?
	ORDER BY slot_start DESC, id ASC
	LIMIT ?`

// ListByConsumer implements Store on the durable adapter inside
// withTenant (schema resolver + SET LOCAL search_path, never derived
// from the kid). It fetches limit+1 rows to decide next_cursor.
func (s *BunStore) ListByConsumer(ctx context.Context, kid, consumerID string, cursor string, limit int) ([]Record, string, error) {
	limit = clampListPageSize(limit)
	consumerKey, err := parseEntityKey(consumerID)
	if err != nil {
		// An unparseable consumer id names no rows in any tenant.
		return []Record{}, "", nil
	}
	var rows []Record
	err = s.withTenant(ctx, kid, func(ctx context.Context, tx bun.Tx) error {
		var scanned []bunBookingRow
		if strings.TrimSpace(cursor) == "" {
			if err := tx.NewRaw(bookingListHeadQuery, consumerKey, limit+1).Scan(ctx, &scanned); err != nil {
				return err
			}
		} else {
			at, afterID, ok := decodeListCursor(cursor)
			if !ok {
				return errors.New("booking: invalid list cursor")
			}
			if err := tx.NewRaw(bookingListByConsumerQuery, consumerKey, at, at, afterID, limit+1).Scan(ctx, &scanned); err != nil {
				return err
			}
		}
		rows = make([]Record, 0, len(scanned))
		for i := range scanned {
			rec, err := scanned[i].record()
			if err != nil {
				return err
			}
			rec.Kid = kid
			rows = append(rows, rec)
		}
		return nil
	})
	if err != nil {
		if strings.Contains(err.Error(), "invalid list cursor") {
			return nil, "", err
		}
		return nil, "", mapStoreError(err)
	}
	next := ""
	if len(rows) > limit {
		next = encodeListCursor(rows[limit-1])
		rows = rows[:limit]
	}
	if rows == nil {
		rows = []Record{}
	}
	return rows, next, nil
}

// bookingListByProviderQuery / bookingListProviderHeadQuery are the
// provider-scoped mirrors of the consumer list queries. Explicit column
// list (no SELECT *); tenant scope comes from withTenant(kid) and the
// row predicate is the caller's own server-derived ProviderID (never a
// request field). Independent callers carry the provider booking role and
// use this same pair inside their own tenant schema.
const bookingListByProviderQuery = `
	SELECT id, org_id, provider_id, consumer_id, status, slot_start, slot_end,
	       idempotency_key, created_by, created_at, confirmed_at, cancelled_at, cancel_reason,
	       ciphertext_lt, ciphertext_lt_nonce, dh_salt, ephemeral_consumer_pubkey,
	       ephemeral_consumer_wrapped_privkey, ephemeral_consumer_wrapped_privkey_nonce,
	       ciphertext_ephemeral, ciphertext_ephemeral_nonce, envelope_booking_id
	FROM bookings
	WHERE provider_id = ?
	  AND (slot_start < ? OR (slot_start = ? AND id > ?))
	ORDER BY slot_start DESC, id ASC
	LIMIT ?`

const bookingListProviderHeadQuery = `
	SELECT id, org_id, provider_id, consumer_id, status, slot_start, slot_end,
	       idempotency_key, created_by, created_at, confirmed_at, cancelled_at, cancel_reason,
	       ciphertext_lt, ciphertext_lt_nonce, dh_salt, ephemeral_consumer_pubkey,
	       ephemeral_consumer_wrapped_privkey, ephemeral_consumer_wrapped_privkey_nonce,
	       ciphertext_ephemeral, ciphertext_ephemeral_nonce, envelope_booking_id
	FROM bookings
	WHERE provider_id = ?
	ORDER BY slot_start DESC, id ASC
	LIMIT ?`

// ListByProvider implements Store on the durable adapter inside withTenant
// (schema resolver + SET LOCAL search_path, never derived from the kid).
// It fetches limit+1 rows to decide next_cursor, mirroring ListByConsumer.
// The kid-first signature keeps tenant scope a compile-time obligation,
// so an independent's rows can never be read across tenant schemas.
func (s *BunStore) ListByProvider(ctx context.Context, kid, providerID string, cursor string, limit int) ([]Record, string, error) {
	limit = clampListPageSize(limit)
	providerKey, err := parseEntityKey(providerID)
	if err != nil {
		// An unparseable provider id names no rows in any tenant.
		return []Record{}, "", nil
	}
	var rows []Record
	err = s.withTenant(ctx, kid, func(ctx context.Context, tx bun.Tx) error {
		var scanned []bunBookingRow
		if strings.TrimSpace(cursor) == "" {
			if err := tx.NewRaw(bookingListProviderHeadQuery, providerKey, limit+1).Scan(ctx, &scanned); err != nil {
				return err
			}
		} else {
			at, afterID, ok := decodeListCursor(cursor)
			if !ok {
				return errors.New("booking: invalid list cursor")
			}
			if err := tx.NewRaw(bookingListByProviderQuery, providerKey, at, at, afterID, limit+1).Scan(ctx, &scanned); err != nil {
				return err
			}
		}
		rows = make([]Record, 0, len(scanned))
		for i := range scanned {
			rec, err := scanned[i].record()
			if err != nil {
				return err
			}
			rec.Kid = kid
			rows = append(rows, rec)
		}
		return nil
	})
	if err != nil {
		if strings.Contains(err.Error(), "invalid list cursor") {
			return nil, "", err
		}
		return nil, "", mapStoreError(err)
	}
	next := ""
	if len(rows) > limit {
		next = encodeListCursor(rows[limit-1])
		rows = rows[:limit]
	}
	if rows == nil {
		rows = []Record{}
	}
	return rows, next, nil
}
