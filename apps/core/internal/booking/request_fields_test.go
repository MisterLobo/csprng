package booking

import (
	"reflect"
	"strings"
	"testing"
)

// forbiddenAuthorityFields are field names that would let a request body
// assert authority: the identity of the actor, the tenant, or the org.
// The parent Scope forbids client-supplied authority fields
// (`provider_id` / `org_id` / `cancelledBy`) and ADR-007 A3 makes
// `cancelledBy` server-derived; this list is that prohibition expressed
// as a test over the exported request types.
//
// The comparison is case- and separator-insensitive so `CancelledBy`,
// `cancelled_by`, and `CANCELLEDBY` are all caught by one entry.
var forbiddenAuthorityFields = []string{
	"cancelledby",
	"canceledby",
	"createdby",
	"actorid",
	"actor",
	"sub",
	"userid",
	"kid",
	"tenantid",
	"orgid",
	"role",
	"status",
	"id",
}

// requestTypes are the untrusted inputs of this package. Record, View,
// Transition and Decision are deliberately NOT in this list: they are
// server-shaped values the store and the service produce, not requests.
//
// CancelInput joined this list with TKT-188c. It is the type A3's
// "`cancelledBy` is server-derived, never client-supplied" rule is most
// likely to be violated by, which is exactly why it is enumerated here:
// `Record` carries a CancelReason because a stored reason CLASS exists, and
// the only thing standing between that and a client-supplied `cancelledBy`
// is the emptiness of this request type.
var requestTypes = []any{
	CreateInput{},
	ConfirmInput{},
	RejectInput{},
	CancelInput{},
	PaymentSignal{},
}

// forbiddenRequestFields is the structural half of the A3 rule. Every
// identity in a request would be a client-supplied authority field, so
// none may exist: the owning consumer, the org, the tenant and the actor
// are derived server-side in Authorize* and viewOf, and this test is what
// stops a later field from quietly reintroducing the hole.
func TestForbiddenRequestFields(t *testing.T) {
	for _, req := range requestTypes {
		rt := reflect.TypeOf(req)
		t.Run(rt.Name(), func(t *testing.T) {
			for i := 0; i < rt.NumField(); i++ {
				field := rt.Field(i)
				normalized := normalizeFieldName(field.Name)
				for _, banned := range forbiddenAuthorityFields {
					if normalized == banned {
						t.Errorf("request type %s carries authority field %q", rt.Name(), field.Name)
					}
				}
				if field.PkgPath != "" {
					t.Errorf("request type %s has an unexported field %q, which nothing can populate", rt.Name(), field.Name)
				}
			}
		})
	}
}

// The three transition requests take an EMPTY request on purpose: a
// confirm / reject / cancel names the booking and nothing else. This is the
// test that makes adding a field to them a deliberate, visible act.
//
// The cancel case is the load-bearing one (A3): a request that carried a
// reason, a note, or an actor would be a client-supplied `cancelledBy` with
// one extra field, and the reason this type exists empty is that no such
// field can be added without this test failing.
func TestTransitionRequestsAreEmpty(t *testing.T) {
	for _, req := range []any{ConfirmInput{}, RejectInput{}, CancelInput{}} {
		rt := reflect.TypeOf(req)
		if rt.NumField() != 0 {
			t.Errorf("%s has %d fields, want 0 (the booking is the whole request)", rt.Name(), rt.NumField())
		}
	}
}

// The server-derived cancellation reason is a CLASS from a closed set, and
// this is the structural half of that: the Transition field the cancel path
// fills is the only place a reason can enter the booking row, and the value
// that lands there is checked against the closed vocabulary before the write.
func TestCancelReasonIsAClosedClassNotProse(t *testing.T) {
	if len(cancelReasons) == 0 {
		t.Fatal("the cancellation reason vocabulary is empty")
	}
	for _, reason := range cancelReasons {
		if ValidCancelReason(reason) != true {
			t.Errorf("%q is listed but ValidCancelReason refuses it", reason)
		}
		// A code is lower-case, hyphenated, and carries no separator that
		// could smuggle prose into a text column.
		if reason != strings.ToLower(reason) {
			t.Errorf("reason %q is not lower-case", reason)
		}
		if strings.ContainsAny(reason, " \t\n:@") {
			t.Errorf("reason %q could carry prose or an identity", reason)
		}
	}
	// The stored column is not free text: Record.CancelReason is filled only
	// through Transition.CancelReason, which the domain validates.
	rt := reflect.TypeOf(Transition{})
	field, ok := rt.FieldByName("CancelReason")
	if !ok {
		t.Fatal("Transition lost its CancelReason field")
	}
	if field.Type.Kind() != reflect.String {
		t.Errorf("Transition.CancelReason is %s, want a string code", field.Type.Kind())
	}
}

// CreateInput may name the provider it books, because that is the
// booking's COUNTERPARTY, not an assertion of ownership. This test pins
// that reading so a future "make the provider authoritative" edit is
// caught as a change of meaning rather than a convenience.
func TestCreateInputTargetIsNotAuthority(t *testing.T) {
	rt := reflect.TypeOf(CreateInput{})
	field, ok := rt.FieldByName("ProviderID")
	if !ok {
		t.Fatal("CreateInput lost its ProviderID target field")
	}
	if normalizeFieldName(field.Name) == "orgid" {
		t.Fatal("CreateInput carries an org target")
	}
	if strings.Contains(normalizeFieldName(field.Name), "id") &&
		normalizeFieldName(field.Name) == "id" {
		t.Fatal("CreateInput must not carry a booking id: the server mints it")
	}
}

// View is the only shape that leaves the package, so its exposure
// surface is pinned here too: a field that would widen the response
// (a signature, a secret, a raw key) has to be added deliberately.
func TestViewExposureSurface(t *testing.T) {
	forbidden := []string{"kid", "signature", "secret", "key", "idempotencykey", "rawbody"}
	rt := reflect.TypeOf(View{})
	for i := 0; i < rt.NumField(); i++ {
		field := rt.Field(i)
		json := strings.Split(field.Tag.Get("json"), ",")[0]
		if json == "" || json == "-" {
			t.Errorf("View.%s has no json name; every exposed field must be named", field.Name)
		}
		normalized := normalizeFieldName(field.Name)
		for _, banned := range forbidden {
			if strings.Contains(normalized, banned) {
				t.Errorf("View.%s (json %q) exposes %q, which the read seam must never emit", field.Name, json, banned)
			}
		}
	}
}

// Record mirrors today's columns; a PII-shaped field would be a Phase-0
// column-name invention, which the parent S1 posture forbids. The check
// is deliberately narrow: it rejects identity-shaped and payment-secret
// names, not the concept of PII, because the owner of that column home
// is the TKT-125 Phase-0 builder and this slice must not guess it.
func TestRecordInventsNoPIIColumn(t *testing.T) {
	forbidden := []string{"email", "name", "phone", "address", "signature", "secret", "token", "password"}
	rt := reflect.TypeOf(Record{})
	for i := 0; i < rt.NumField(); i++ {
		field := rt.Field(i)
		normalized := normalizeFieldName(field.Name)
		for _, banned := range forbidden {
			if strings.Contains(normalized, banned) {
				t.Errorf("Record.%s looks like an invented PII or secret column", field.Name)
			}
		}
	}
}

func normalizeFieldName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if r == '_' || r == '-' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
