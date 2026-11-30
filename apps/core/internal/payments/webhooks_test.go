package payments

// TKT-316i (S2) — seam unit tests for the webhook ingress. The
// split-literal idiom is pinned (S-14): no contiguous whsec-prefix
// literal anywhere in this package.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

const testWebhookSecret = "whsec" + "_test_" + "316i_unit_vector"

func signTestPayload(secret string, ts int64, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(strconv.FormatInt(ts, 10) + "." + string(payload)))
	return hex.EncodeToString(mac.Sum(nil))
}

func stripeSignatureHeader(ts int64, v1s ...string) string {
	parts := []string{fmt.Sprintf("t=%d", ts)}
	for _, v := range v1s {
		parts = append(parts, "v1="+v)
	}
	return strings.Join(parts, ",")
}

func cannedEventBody(id, eventType string) []byte {
	return []byte(fmt.Sprintf(`{"id":%q,"type":%q}`, id, eventType))
}

// ---------- fakes ----------

type fakeEndpointStore struct {
	byHint       map[uuid.UUID]*WebhookEndpointRecord
	byAccount    map[string]*WebhookEndpointRecord
	insertCalls  int
	insertErr    error
	insertResult []bool // consumed in order; last value repeats
	mu           sync.Mutex
	resolveErr   error
}

func newFakeEndpointStore() *fakeEndpointStore {
	return &fakeEndpointStore{byHint: map[uuid.UUID]*WebhookEndpointRecord{}, byAccount: map[string]*WebhookEndpointRecord{}}
}

func (f *fakeEndpointStore) ResolveByHint(_ context.Context, hint uuid.UUID) (*WebhookEndpointRecord, error) {
	if f.resolveErr != nil {
		return nil, f.resolveErr
	}
	return f.byHint[hint], nil
}

func (f *fakeEndpointStore) ResolveByConnectedAccount(_ context.Context, account string) (*WebhookEndpointRecord, error) {
	if f.resolveErr != nil {
		return nil, f.resolveErr
	}
	return f.byAccount[account], nil
}

func (f *fakeEndpointStore) InsertEventAbsent(_ context.Context, tenantID *uuid.UUID, row WebhookEventInsert) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.insertCalls++
	if f.insertErr != nil {
		return false, f.insertErr
	}
	if len(f.insertResult) == 0 {
		return true, nil
	}
	r := f.insertResult[0]
	f.insertResult = f.insertResult[1:]
	return r, nil
}

type fakeDecrypter struct {
	secret map[string]string // kid → plaintext
	err    error
}

func (f fakeDecrypter) Decrypt(_ context.Context, ciphertext []byte, kid string) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	s, ok := f.secret[kid]
	if !ok {
		return nil, errors.New("decrypt: unknown kid")
	}
	return []byte(s), nil
}

type fakeAttribution struct {
	rows []IntegrationAttribution
	err  error
}

func (f *fakeAttribution) WriteIntegrationAttribution(_ context.Context, row IntegrationAttribution) error {
	if f.err != nil {
		return f.err
	}
	f.rows = append(f.rows, row)
	return nil
}

// ---------- fixtures ----------

type ingressFixture struct {
	ingress *WebhookIngress
	store   *fakeEndpointStore
	attr    *fakeAttribution
	hint    uuid.UUID
	rec     *WebhookEndpointRecord
	tid     uuid.UUID
}

func newIngressFixture(t *testing.T, mode string) *ingressFixture {
	t.Helper()
	tid := uuid.New()
	hint := uuid.New()
	tenantID := tid
	rec := &WebhookEndpointRecord{
		TenantID:         &tenantID,
		Mode:             mode,
		Type:             "stripe",
		WeID:             "we_test_316i_fixture",
		SecretCiphertext: []byte(testWebhookSecret), // in-envelope form; TestPlainDecrypter rides it
		Kid:              "kid/fixture/" + mode,
		ActiveStatus:     "test_only",
	}
	store := newFakeEndpointStore()
	store.byHint[hint] = rec
	attr := &fakeAttribution{}
	ingress, err := NewWebhookIngress(store, fakeDecrypter{secret: map[string]string{rec.Kid: testWebhookSecret}}, attr)
	if err != nil {
		t.Fatal(err)
	}
	return &ingressFixture{ingress: ingress, store: store, attr: attr, hint: hint, rec: rec, tid: tid}
}

func (f *ingressFixture) signedRequest(t *testing.T, eventID, eventType string) WebhookIngressRequest {
	t.Helper()
	body := cannedEventBody(eventID, eventType)
	ts := time.Now().Unix()
	return WebhookIngressRequest{
		Lane:            WebhookLaneTenant,
		Hint:            "whp_" + f.hint.String(),
		RawBody:         body,
		StripeSignature: stripeSignatureHeader(ts, signTestPayload(testWebhookSecret, ts, body)),
	}
}

func assertUniformRefusal(t *testing.T, resp WebhookIngressResponse) {
	t.Helper()
	if resp.StatusCode != UniformRefusalStatusCode {
		t.Fatalf("status = %d, want %d (uniform refusal)", resp.StatusCode, UniformRefusalStatusCode)
	}
	if string(resp.Body) != UniformRefusalBody {
		t.Fatalf("body = %q, want %q", resp.Body, UniformRefusalBody)
	}
	if resp.ContentType != WebhookContentType {
		t.Fatalf("content-type = %q, want %q", resp.ContentType, WebhookContentType)
	}
}

// ---------- primitive ----------

func TestVerifyStripeSignatureValidAndTampered(t *testing.T) {
	body := cannedEventBody("evt_test_prim_1", "invoice.payment_succeeded")
	ts := time.Now().Unix()
	sig := signTestPayload(testWebhookSecret, ts, body)
	if err := VerifyStripeSignature(body, testWebhookSecret, ts, sig); err != nil {
		t.Fatalf("valid signature refused: %v", err)
	}
	if err := VerifyStripeSignature(body, testWebhookSecret, ts, "deadbeef"); err == nil {
		t.Fatal("tampered signature accepted")
	}
	if err := VerifyStripeSignature(body, testWebhookSecret, ts, "zz-not-hex"); err == nil {
		t.Fatal("non-hex signature accepted")
	}
	tampered := append([]byte(nil), body...)
	tampered[len(tampered)-1] ^= 0x01
	if err := VerifyStripeSignature(tampered, testWebhookSecret, ts, sig); err == nil {
		t.Fatal("tampered payload accepted")
	}
}

func TestVerifyStripeSignatureToleranceBoundary(t *testing.T) {
	body := cannedEventBody("evt_test_prim_2", "invoice.payment_succeeded")
	now := time.Now().Unix()
	for _, tc := range []struct {
		name string
		ts   int64
		ok   bool
	}{
		{"past within tolerance", now - 299, true},
		{"past beyond tolerance", now - 301, false},
		{"future within tolerance", now + 299, true},
		{"future beyond tolerance", now + 301, false},
		{"zero timestamp", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sig := signTestPayload(testWebhookSecret, tc.ts, body)
			err := VerifyStripeSignature(body, testWebhookSecret, tc.ts, sig)
			if tc.ok && err != nil {
				t.Fatalf("within-tolerance timestamp refused: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("out-of-tolerance timestamp accepted")
			}
		})
	}
}

func TestIsWebhookEventWhitelistedClosedSet(t *testing.T) {
	want := []string{
		"customer.subscription.created",
		"customer.subscription.updated",
		"customer.subscription.deleted",
		"customer.subscription.trial_will_end",
		"invoice.payment_succeeded",
		"invoice.payment_failed",
		"account.updated",
		"account.application.deauthorized",
		"charge.dispute.created",
		"charge.dispute.updated",
		"charge.dispute.closed",
	}
	for _, e := range want {
		if !IsWebhookEventWhitelisted(e) {
			t.Errorf("%q must be whitelisted", e)
		}
	}
	for _, e := range []string{
		"",
		"customer.subscription.",
		"customer.subscriptioncreate",
		"customer.created",
		"invoice.payment_failed_extra",
		"account.application.authorized",
		"charge.dispute.",
		"charge.refunded",
		"payment_intent.succeeded",
	} {
		if IsWebhookEventWhitelisted(e) {
			t.Errorf("%q must NOT be whitelisted", e)
		}
	}
}

// ---------- ingress: the pinned matrix ----------

func TestWebhookIngressFirstDeliveryRecordsAndAcks(t *testing.T) {
	f := newIngressFixture(t, "test")
	req := f.signedRequest(t, "evt_test_first_1", "invoice.payment_succeeded")
	resp := f.ingress.Handle(context.Background(), req)
	if resp.StatusCode != 200 || string(resp.Body) != WebhookOKBody {
		t.Fatalf("first delivery: status=%d body=%q, want 200 %q", resp.StatusCode, resp.Body, WebhookOKBody)
	}
	if f.store.insertCalls != 1 {
		t.Fatalf("dedup insert calls = %d, want 1", f.store.insertCalls)
	}
	if len(f.attr.rows) != 1 {
		t.Fatalf("attribution rows = %d, want 1 (receipt-before-wire)", len(f.attr.rows))
	}
	row := f.attr.rows[0]
	if row.Lane != "tenant" || row.IntegrationType != "stripe" || row.EventID != "evt_test_first_1" || row.Scope != f.tid.String() {
		t.Fatalf("attribution payload = %+v, want {tenant %s stripe evt_test_first_1}", row, f.tid)
	}
}

func TestWebhookIngressReplayNoOps(t *testing.T) {
	f := newIngressFixture(t, "test")
	f.store.insertResult = []bool{true, false} // winner then loser
	for i := range 2 {
		req := f.signedRequest(t, "evt_test_replay_1", "invoice.payment_succeeded")
		resp := f.ingress.Handle(context.Background(), req)
		if resp.StatusCode != 200 || string(resp.Body) != WebhookOKBody {
			t.Fatalf("delivery %d: status=%d body=%q, want 200 %q", i+1, resp.StatusCode, resp.Body, WebhookOKBody)
		}
	}
	if f.store.insertCalls != 2 {
		t.Fatalf("dedup insert calls = %d, want 2 (both deliveries attempted)", f.store.insertCalls)
	}
}

func TestWebhookIngressUnknownEventTypeAcksNoOp(t *testing.T) {
	f := newIngressFixture(t, "test")
	req := f.signedRequest(t, "evt_test_unknown_1", "mystery.unwhitelisted")
	resp := f.ingress.Handle(context.Background(), req)
	if resp.StatusCode != 200 || string(resp.Body) != WebhookOKBody {
		t.Fatalf("un-whitelisted verified event: status=%d body=%q, want 200 %q", resp.StatusCode, resp.Body, WebhookOKBody)
	}
	if f.store.insertCalls != 1 {
		t.Fatal("un-whitelisted event must still be recorded (R9)")
	}
}

func TestWebhookIngressTransactionalFailureRefuses(t *testing.T) {
	f := newIngressFixture(t, "test")
	f.store.insertErr = errors.New("db: connection reset")
	req := f.signedRequest(t, "evt_test_txfail_1", "invoice.payment_succeeded")
	assertUniformRefusal(t, f.ingress.Handle(context.Background(), req))
}

func TestWebhookIngressSinkFailureRefusesAndWritesNoLedgerRow(t *testing.T) { // AC6
	f := newIngressFixture(t, "test")
	f.attr.err = errors.New("audit: sink unavailable")
	req := f.signedRequest(t, "evt_test_sinkfail_1", "invoice.payment_succeeded")
	assertUniformRefusal(t, f.ingress.Handle(context.Background(), req))
	if f.store.insertCalls != 0 {
		t.Fatal("sink failure must refuse BEFORE the dedup row is written — InsertEventAbsent was called")
	}
}

func TestWebhookIngressAttributionRowCarriesNoSecretOrBodyBytes(t *testing.T) { // AC6
	f := newIngressFixture(t, "test")
	req := f.signedRequest(t, "evt_test_attr_1", "charge.dispute.created")
	_ = f.ingress.Handle(context.Background(), req)
	if len(f.attr.rows) != 1 {
		t.Fatalf("attribution rows = %d, want 1", len(f.attr.rows))
	}
	row := f.attr.rows[0]
	fields := []string{row.Lane, row.Scope, row.IntegrationType, row.EventID}
	for _, s := range fields {
		if strings.Contains(s, "whsec") || strings.Contains(s, string(req.RawBody)) {
			t.Fatalf("attribution field %q leaks secret or body bytes", s)
		}
	}
}

func TestWebhookIngressPerModeMatrix(t *testing.T) { // AC3(v): per-whp_ × test|live × tenant lane
	for _, mode := range []string{"test", "live"} {
		t.Run(mode, func(t *testing.T) {
			f := newIngressFixture(t, mode)
			req := f.signedRequest(t, "evt_test_matrix_"+mode, "customer.subscription.updated")
			resp := f.ingress.Handle(context.Background(), req)
			if resp.StatusCode != 200 {
				t.Fatalf("mode %s: status = %d, want 200", mode, resp.StatusCode)
			}
		})
	}
}

func TestWebhookIngressUniformRefusalByteIdentityAcrossFailureClasses(t *testing.T) { // R2
	base := newIngressFixture(t, "test")

	// fixture with failing decrypter
	badKidStore := newFakeEndpointStore()
	tid := uuid.New()
	tenantID := tid
	hintBad := uuid.New()
	badKidStore.byHint[hintBad] = &WebhookEndpointRecord{TenantID: &tenantID, Mode: "test", Type: "stripe", WeID: "we_test_badkid", SecretCiphertext: []byte("ct"), Kid: "kid/unknown", ActiveStatus: "test_only"}
	badKidIngress, err := NewWebhookIngress(badKidStore, fakeDecrypter{secret: map[string]string{}}, &fakeAttribution{})
	if err != nil {
		t.Fatal(err)
	}

	// platform-lane row at this door
	platformStore := newFakeEndpointStore()
	platformHint := uuid.New()
	platformStore.byHint[platformHint] = &WebhookEndpointRecord{TenantID: nil, Mode: "live", Type: "stripe", WeID: "we_test_platform", SecretCiphertext: []byte("ct"), Kid: "kid/platform", ActiveStatus: "live"}
	platformIngress, err := NewWebhookIngress(platformStore, fakeDecrypter{secret: map[string]string{"kid/platform": testWebhookSecret}}, &fakeAttribution{})
	if err != nil {
		t.Fatal(err)
	}

	// unknown hint
	unknownHintStore := newFakeEndpointStore()
	unknownHintIngress, err := NewWebhookIngress(unknownHintStore, fakeDecrypter{secret: map[string]string{}}, &fakeAttribution{})
	if err != nil {
		t.Fatal(err)
	}

	body := cannedEventBody("evt_test_uniform_1", "invoice.payment_succeeded")
	ts := time.Now().Unix()
	goodSig := stripeSignatureHeader(ts, signTestPayload(testWebhookSecret, ts, body))

	cases := map[string]WebhookIngressResponse{
		"wrong lane":                 base.ingress.Handle(context.Background(), WebhookIngressRequest{Lane: "platform", Hint: "whp_" + base.hint.String(), RawBody: body, StripeSignature: goodSig}),
		"oversized body":             base.ingress.Handle(context.Background(), WebhookIngressRequest{Lane: WebhookLaneTenant, Hint: "whp_" + base.hint.String(), RawBody: make([]byte, WebhookMaxBodyBytes+1), StripeSignature: goodSig}),
		"malformed signature header": base.ingress.Handle(context.Background(), WebhookIngressRequest{Lane: WebhookLaneTenant, Hint: "whp_" + base.hint.String(), RawBody: body, StripeSignature: "not-a-signature"}),
		"malformed hint":             base.ingress.Handle(context.Background(), WebhookIngressRequest{Lane: WebhookLaneTenant, Hint: "whp_NOT-A-UUID", RawBody: body, StripeSignature: goodSig}),
		"unknown hint":               unknownHintIngress.Handle(context.Background(), WebhookIngressRequest{Lane: WebhookLaneTenant, Hint: "whp_" + uuid.New().String(), RawBody: body, StripeSignature: goodSig}),
		"platform-lane row":          platformIngress.Handle(context.Background(), WebhookIngressRequest{Lane: WebhookLaneTenant, Hint: "whp_" + platformHint.String(), RawBody: body, StripeSignature: stripeSignatureHeader(ts, signTestPayload(testWebhookSecret, ts, body))}),
		"decrypt failure":            badKidIngress.Handle(context.Background(), WebhookIngressRequest{Lane: WebhookLaneTenant, Hint: "whp_" + hintBad.String(), RawBody: body, StripeSignature: goodSig}),
		"bad signature":              base.ingress.Handle(context.Background(), WebhookIngressRequest{Lane: WebhookLaneTenant, Hint: "whp_" + base.hint.String(), RawBody: body, StripeSignature: stripeSignatureHeader(ts, "deadbeef")}),
		"stale timestamp":            base.ingress.Handle(context.Background(), WebhookIngressRequest{Lane: WebhookLaneTenant, Hint: "whp_" + base.hint.String(), RawBody: body, StripeSignature: stripeSignatureHeader(ts-301, signTestPayload(testWebhookSecret, ts-301, body))}),
	}
	for name, resp := range cases {
		if resp.StatusCode != UniformRefusalStatusCode || string(resp.Body) != UniformRefusalBody {
			t.Errorf("%s: status=%d body=%q — not the uniform refusal class", name, resp.StatusCode, resp.Body)
		}
	}
}

func TestWebhookIngressMisdirectedHintFailsHMAC(t *testing.T) { // R-9(vi)
	// A valid hint naming endpoint B, presented with bytes signed by
	// endpoint A's secret: HMAC fails; uniform refusal, never an oracle.
	body := cannedEventBody("evt_test_misdirect_1", "invoice.payment_succeeded")
	ts := time.Now().Unix()
	req := WebhookIngressRequest{
		Lane:            WebhookLaneTenant,
		Hint:            "whp_" + uuid.New().String(), // valid-grammar hint, wrong endpoint
		RawBody:         body,
		StripeSignature: stripeSignatureHeader(ts, signTestPayload(testWebhookSecret, ts, body)), // signed by the fixture A secret
	}
	bStore := newFakeEndpointStore()
	bTid := uuid.New()
	bTenant := bTid
	bHint := uuid.MustParse(req.Hint[len("whp_"):])
	bStore.byHint[bHint] = &WebhookEndpointRecord{TenantID: &bTenant, Mode: "test", Type: "stripe", WeID: "we_test_b", SecretCiphertext: []byte("ct"), Kid: "kid/b", ActiveStatus: "test_only"}
	bIngress, err := NewWebhookIngress(bStore, fakeDecrypter{secret: map[string]string{"kid/b": "whsec" + "_test_b_other_secret"}}, &fakeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	assertUniformRefusal(t, bIngress.Handle(context.Background(), req))
}

func TestWebhookCandidateSelectorAccountLimb(t *testing.T) {
	// account limb: enrolled account selects the endpoint.
	acct := "acct_test_316i_enrolled"
	store := newFakeEndpointStore()
	tid := uuid.New()
	tenantID := tid
	rec := &WebhookEndpointRecord{TenantID: &tenantID, Mode: "live", Type: "stripe", WeID: "we_test_acct", SecretCiphertext: []byte(testWebhookSecret), Kid: "kid/acct", ConnectedAccountID: &acct, ActiveStatus: "live"}
	store.byAccount[acct] = rec
	attr := &fakeAttribution{}
	ingress, err := NewWebhookIngress(store, fakeDecrypter{secret: map[string]string{"kid/acct": testWebhookSecret}}, attr)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(fmt.Sprintf(`{"id":"evt_test_acct_1","type":"account.updated","account":%q}`, acct))
	ts := time.Now().Unix()
	req := WebhookIngressRequest{Lane: WebhookLaneTenant, Hint: "", RawBody: body, StripeSignature: stripeSignatureHeader(ts, signTestPayload(testWebhookSecret, ts, body))}
	resp := ingress.Handle(context.Background(), req)
	if resp.StatusCode != 200 {
		t.Fatalf("account-selected delivery: status = %d, want 200", resp.StatusCode)
	}

	// account-candidate mismatch: account present but NOT enrolled ⇒ refusal.
	body2 := []byte(`{"id":"evt_test_acct_2","type":"account.updated","account":"acct_test_316i_stranger"}`)
	ts2 := time.Now().Unix()
	req2 := WebhookIngressRequest{Lane: WebhookLaneTenant, Hint: "", RawBody: body2, StripeSignature: stripeSignatureHeader(ts2, signTestPayload(testWebhookSecret, ts2, body2))}
	assertUniformRefusal(t, ingress.Handle(context.Background(), req2))

	// hint present + account present: hint wins; account never consulted.
	storeHint := newFakeEndpointStore()
	hint := uuid.New()
	tid3 := uuid.New()
	t3 := tid3
	storeHint.byHint[hint] = &WebhookEndpointRecord{TenantID: &t3, Mode: "test", Type: "stripe", WeID: "we_test_hintwins", SecretCiphertext: []byte(testWebhookSecret), Kid: "kid/hint", ActiveStatus: "test_only"}
	attr3 := &fakeAttribution{}
	ingress3, err := NewWebhookIngress(storeHint, fakeDecrypter{secret: map[string]string{"kid/hint": testWebhookSecret}}, attr3)
	if err != nil {
		t.Fatal(err)
	}
	body3 := []byte(fmt.Sprintf(`{"id":"evt_test_acct_3","type":"account.updated","account":%q}`, acct))
	ts3 := time.Now().Unix()
	req3 := WebhookIngressRequest{Lane: WebhookLaneTenant, Hint: "whp_" + hint.String(), RawBody: body3, StripeSignature: stripeSignatureHeader(ts3, signTestPayload(testWebhookSecret, ts3, body3))}
	resp3 := ingress3.Handle(context.Background(), req3)
	if resp3.StatusCode != 200 {
		t.Fatalf("hint-wins delivery: status = %d, want 200", resp3.StatusCode)
	}
}

func TestNewWebhookIngressFailsClosed(t *testing.T) {
	if _, err := NewWebhookIngress(nil, fakeDecrypter{}, &fakeAttribution{}); err == nil {
		t.Fatal("nil store accepted")
	}
	if _, err := NewWebhookIngress(newFakeEndpointStore(), nil, &fakeAttribution{}); err == nil {
		t.Fatal("nil decrypter accepted")
	}
	if _, err := NewWebhookIngress(newFakeEndpointStore(), fakeDecrypter{}, nil); err == nil {
		t.Fatal("nil attribution sink accepted")
	}
}
