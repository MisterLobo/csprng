package observability

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	otelLog "go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/sdk/log"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

const testEndpoint = "127.0.0.1:4317"

// fakeExporter is the hermetic in-memory adapter behind the exporter
// seam. No socket, port, DSN or credential is involved in these tests.
type fakeExporter struct {
	mu      sync.Mutex
	records []log.Record
}

func (f *fakeExporter) Export(_ context.Context, records []log.Record) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range records {
		f.records = append(f.records, r.Clone())
	}
	return nil
}

func (f *fakeExporter) Shutdown(context.Context) error   { return nil }
func (f *fakeExporter) ForceFlush(context.Context) error { return nil }

func (f *fakeExporter) snapshot() []log.Record {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]log.Record, len(f.records))
	copy(out, f.records)
	return out
}

func fakeFactory(exp log.Exporter, production bool) exporterFactory {
	return func(_ context.Context, _ string) (log.Exporter, error) {
		if production {
			return nil, fmt.Errorf("fake exporter refuses production boot")
		}
		return exp, nil
	}
}

func newFakeSink(t *testing.T, exp log.Exporter) io.Closer {
	t.Helper()
	closer, err := newLogSink(context.Background(), testEndpoint, fakeFactory(exp, false))
	if err != nil {
		t.Fatalf("newLogSink with fake exporter: %v", err)
	}
	return closer
}

// forbiddenFixture names live in tests only. The production exporter must
// never contain them (TKT-401 R3 is a denylist, not an allowlist).
var forbiddenFixture = []struct{ key, value string }{
	{"bearer", "Bearer abcd1234"},
	{"jwt_claim", "sub=user-42"},
	{"session_token", "tok-9f8e7d"},
	{"email_address", "someone@example.com"},
	{"uuid_ref", "550e8400-e29b-41d4-a716-446655440000"},
	{"stripe_reference", "pi_3ABCDE"},
	{"idempotency_key", "idem-77"},
	{"password", "hunter2"},
	{"secret_note", "top-secret-note"},
	{"raw_sql", "SELECT email FROM users"},
	{"display_name", "Ada Lovelace"},
	{"external_error", "upstream said no"},
}

// checkRecord asserts the closed key set and scans the emitted values for
// every forbidden key/value pattern in the adversarial fixture.
func checkRecord(t *testing.T, r log.Record, saw map[string]bool) {
	t.Helper()
	if r.Severity() < otelLog.SeverityInfo {
		t.Errorf("exported a sub-INFO record: %v", r.Severity())
	}
	body := r.Body().AsString()
	for _, bad := range forbiddenFixture {
		if strings.Contains(strings.ToLower(body), strings.ToLower(bad.value)) {
			t.Errorf("record body carried forbidden value for %q", bad.key)
		}
	}
	r.WalkAttributes(func(kv attribute.KeyValue) bool {
		key := string(kv.Key)
		saw[key] = true
		if _, ok := exportAttributeKeys[key]; !ok {
			t.Errorf("exported attribute %q is outside the closed set", key)
			return true
		}
		value := kv.Value.AsString()
		for _, bad := range forbiddenFixture {
			if strings.EqualFold(key, bad.key) {
				t.Errorf("exported forbidden key %q", key)
			}
			if strings.Contains(strings.ToLower(value), strings.ToLower(bad.value)) {
				t.Errorf("attribute %q carried forbidden value for %q", key, bad.key)
			}
		}
		return true
	})
}

func TestOTLPLogDebugRefused(t *testing.T) {
	exp := &fakeExporter{}
	sink := newFakeSink(t, exp)
	core, ok := CoreOf(sink)
	if !ok {
		t.Fatal("CoreOf did not return the export core")
	}
	if core.Enabled(zap.DebugLevel) {
		t.Fatal("export core enabled DEBUG")
	}
	if !core.Enabled(zap.InfoLevel) {
		t.Fatal("export core refused INFO")
	}

	localCore, logs := observer.New(zap.DebugLevel)
	logger := zap.New(TeeCore(localCore, core))
	logger.Debug("debug-stays-local")
	logger.Info("info-is-exported")
	if err := sink.Close(); err != nil {
		t.Fatalf("sink close: %v", err)
	}

	recs := exp.snapshot()
	if len(recs) != 1 {
		t.Fatalf("exported %d records, want exactly 1 (INFO only)", len(recs))
	}
	if recs[0].Severity() != otelLog.SeverityInfo {
		t.Errorf("record severity = %v, want INFO", recs[0].Severity())
	}
	if recs[0].Body().AsString() != "info-is-exported" {
		t.Errorf("record body = %q", recs[0].Body().AsString())
	}
	if got := logs.FilterMessage("debug-stays-local").Len(); got != 1 {
		t.Errorf("local core saw %d DEBUG entries, want 1", got)
	}
}

func TestOTLPLogAllowlistOnly(t *testing.T) {
	exp := &fakeExporter{}
	sink := newFakeSink(t, exp)
	core, ok := CoreOf(sink)
	if !ok {
		t.Fatal("CoreOf did not return the export core")
	}
	logger := zap.New(core)

	fields := make([]zap.Field, 0, len(forbiddenFixture)+6)
	fields = append(fields,
		zap.String(ExportAttrReasonCode, "R-1"),
		zap.String(ExportAttrCauseClass, "validation"),
		zap.String(ExportAttrRPC, "Book"),
		zap.String(ExportAttrStatus, "ok"),
		zap.String(ExportAttrRole, "provider"),
		zap.String(ExportAttrRequestID, "req-1"),
	)
	for _, bad := range forbiddenFixture {
		fields = append(fields, zap.String(bad.key, bad.value))
	}
	logger.Info("redacted message body", fields...)
	logger.With(zap.String("bearer", "With-path-value")).Info("second body")

	if err := sink.Close(); err != nil {
		t.Fatalf("sink close: %v", err)
	}
	recs := exp.snapshot()
	if len(recs) != 2 {
		t.Fatalf("exported %d records, want 2", len(recs))
	}
	saw := map[string]bool{}
	for _, r := range recs {
		checkRecord(t, r, saw)
	}
	for _, key := range []string{
		ExportAttrServiceName, ExportAttrServiceVersion, ExportAttrSeverity,
		ExportAttrReasonCode, ExportAttrCauseClass, ExportAttrRPC,
		ExportAttrStatus, ExportAttrRole, ExportAttrRequestID,
	} {
		if !saw[key] {
			t.Errorf("closed attribute %q was not exported", key)
		}
	}
}

func TestOTLPLogEmptyEndpointRefusesBoot(t *testing.T) {
	for _, endpoint := range []string{"", "   "} {
		closer, err := NewLogSink(endpoint)
		if err == nil {
			t.Errorf("NewLogSink(%q) succeeded, want refusal", endpoint)
		}
		if closer != nil {
			t.Errorf("NewLogSink(%q) returned a sink on refusal", endpoint)
		}
	}
	called := false
	_, err := newLogSink(context.Background(), "", func(context.Context, string) (log.Exporter, error) {
		called = true
		return &fakeExporter{}, nil
	})
	if err == nil {
		t.Fatal("empty endpoint reached a usable sink")
	}
	if called {
		t.Fatal("exporter factory was called despite empty endpoint")
	}
}

func TestOTLPLogInvalidEndpointRefusesBoot(t *testing.T) {
	for _, endpoint := range []string{
		"http://collector:4317",
		"collector",
		"collector:abc",
		"collector:70000",
		"collector:4317 extra",
	} {
		closer, err := NewLogSink(endpoint)
		if err == nil {
			t.Errorf("NewLogSink(%q) succeeded, want refusal", endpoint)
		}
		if closer != nil {
			t.Errorf("NewLogSink(%q) returned a sink on refusal", endpoint)
		}
	}
}

func TestOTLPLogFakeExporterRefusesProd(t *testing.T) {
	exp := &fakeExporter{}
	if _, err := newLogSink(context.Background(), testEndpoint, fakeFactory(exp, true)); err == nil {
		t.Fatal("fake exporter booted as the production exporter")
	}
	closer, err := newLogSink(context.Background(), testEndpoint, fakeFactory(exp, false))
	if err != nil {
		t.Fatalf("fake exporter refused a non-production boot: %v", err)
	}
	if err := closer.Close(); err != nil {
		t.Fatalf("sink close: %v", err)
	}
}

func TestOTLPLogGenericDiagnosticNoTarget(t *testing.T) {
	target := "collector.internal.example:4317"
	_, err := NewLogSink("http://" + target)
	if err == nil {
		t.Fatal("malformed endpoint with a target succeeded")
	}
	const want = "server: refusing boot: log export initialization failed"
	if BootDiagnostic != want {
		t.Errorf("BootDiagnostic = %q, want %q", BootDiagnostic, want)
	}
	if strings.Contains(BootDiagnostic, target) {
		t.Error("boot diagnostic disclosed the endpoint target")
	}
	if strings.Contains(BootDiagnostic, err.Error()) {
		t.Error("boot diagnostic disclosed exporter failure detail")
	}
	if regexp.MustCompile(`[A-Za-z0-9.-]+:[0-9]{2,5}`).MatchString(BootDiagnostic) {
		t.Error("boot diagnostic contains endpoint-shaped detail")
	}
}
