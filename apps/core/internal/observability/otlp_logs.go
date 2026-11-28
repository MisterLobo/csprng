package observability

import (
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	otelLog "go.opentelemetry.io/otel/log"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.27.0"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

const (
	serviceName    = "csprng-core"
	serviceVersion = "0.1.0"
)

// BootDiagnostic is the only text emitted when log export cannot be
// initialized. It carries no endpoint, exporter or other target detail:
// callers print this literal and nothing derived from the failure.
const BootDiagnostic = "server: refusing boot: log export initialization failed"

// Closed set of exported record attribute keys (TKT-414a R4). These are
// OTLP record attributes only — never stream labels (ADR-006a D2). No
// other key can reach the export core: exportField is the sole conversion
// point and it drops every key outside this set.
const (
	ExportAttrServiceName    = "service.name"
	ExportAttrServiceVersion = "service.version"
	ExportAttrSeverity       = "severity"
	ExportAttrReasonCode     = "reason_code"
	ExportAttrCauseClass     = "cause_class"
	ExportAttrRPC            = "rpc"
	ExportAttrStatus         = "status"
	ExportAttrRole           = "role"
	ExportAttrRequestID      = "request_id"
)

var exportAttributeKeys = map[string]struct{}{
	ExportAttrServiceName:    {},
	ExportAttrServiceVersion: {},
	ExportAttrSeverity:       {},
	ExportAttrReasonCode:     {},
	ExportAttrCauseClass:     {},
	ExportAttrRPC:            {},
	ExportAttrStatus:         {},
	ExportAttrRole:           {},
	ExportAttrRequestID:      {},
}

// exporterFactory is the hermetic seam: production builds an OTLP gRPC
// exporter, tests supply an in-memory one. It takes the endpoint
// explicitly so a second environment name can never override it (R2).
type exporterFactory func(context.Context, string) (sdklog.Exporter, error)

func grpcExporterFactory(ctx context.Context, endpoint string) (sdklog.Exporter, error) {
	exp, err := otlploggrpc.New(ctx,
		otlploggrpc.WithEndpoint(endpoint),
		otlploggrpc.WithInsecure(),
	)
	if err != nil {
		return nil, fmt.Errorf("create log exporter: %w", err)
	}
	return exp, nil
}

// validateEndpoint refuses an absent or non-host:port value. An explicit
// endpoint is required because a bare environment value may carry a
// scheme or resolve to an empty host; neither is a valid gRPC endpoint.
func validateEndpoint(endpoint string) error {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		return fmt.Errorf("empty log export endpoint")
	}
	if strings.Contains(ep, "://") || strings.ContainsAny(ep, " \t\r\n") {
		return fmt.Errorf("malformed log export endpoint")
	}
	host, port, err := net.SplitHostPort(ep)
	if err != nil || host == "" || port == "" {
		return fmt.Errorf("malformed log export endpoint")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("malformed log export endpoint")
	}
	return nil
}

// LogSink owns the provider lifecycle and the filtered export core.
type LogSink struct {
	provider *sdklog.LoggerProvider
	core     zapcore.Core
}

// Core returns the Info-and-above export core for the logger.
func (s *LogSink) Core() zapcore.Core { return s.core }

// sinkShutdownTimeout bounds the drain so an unreachable endpoint cannot
// hold process shutdown hostage; it never affects the export path.
const sinkShutdownTimeout = 2 * time.Second

// Close flushes the batch processor and shuts the provider down.
func (s *LogSink) Close() error {
	if s == nil || s.provider == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), sinkShutdownTimeout)
	defer cancel()
	return s.provider.Shutdown(ctx)
}

// CoreOf extracts the export core from a sink returned by NewLogSink.
// A foreign implementation cannot masquerade as the wired export leg.
func CoreOf(closer io.Closer) (zapcore.Core, bool) {
	s, ok := closer.(*LogSink)
	if !ok || s.core == nil {
		return nil, false
	}
	return s.core, true
}

// NewLogSink builds the OTLP log sink from the one endpoint Core already
// reads. An empty/malformed endpoint or a failed exporter is an error; the
// caller must refuse boot rather than continue with a local-only logger.
func NewLogSink(endpoint string) (io.Closer, error) {
	return newLogSink(context.Background(), endpoint, grpcExporterFactory)
}

func newLogSink(ctx context.Context, endpoint string, factory exporterFactory) (io.Closer, error) {
	if err := validateEndpoint(endpoint); err != nil {
		return nil, err
	}
	exp, err := factory(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("build log exporter: %w", err)
	}
	provider := sdklog.NewLoggerProvider(
		sdklog.WithProcessor(sdklog.NewBatchProcessor(exp)),
		sdklog.WithResource(resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName(serviceName),
			semconv.ServiceVersion(serviceVersion),
		)),
	)
	// The level gate lives on the core, not on a write syncer: a writer
	// cannot see the level before serialization, so DEBUG would leak.
	enabler := zap.LevelEnablerFunc(func(l zapcore.Level) bool {
		return l >= zapcore.InfoLevel
	})
	return &LogSink{
		provider: provider,
		core: &exportCore{
			LevelEnabler: enabler,
			logger:       provider.Logger(serviceName),
		},
	}, nil
}

// TeeCore composes the local logger with the filtered export leg. It is
// the single seam used by the server wiring and by tests.
func TeeCore(local, export zapcore.Core) zapcore.Core {
	return zapcore.NewTee(local, export)
}

// exportCore is a zapcore.Core that turns each enabled entry into exactly
// one OTLP log record carrying only the closed attribute set.
type exportCore struct {
	zapcore.LevelEnabler
	logger otelLog.Logger
	fields []zapcore.Field
}

func (c *exportCore) Enabled(l zapcore.Level) bool {
	return c.LevelEnabler.Enabled(l)
}

func (c *exportCore) Check(e zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if !c.Enabled(e.Level) {
		return ce
	}
	return ce.AddCore(e, c)
}

func (c *exportCore) With(fields []zapcore.Field) zapcore.Core {
	clone := *c
	clone.fields = append(append([]zapcore.Field(nil), c.fields...), fields...)
	return &clone
}

func (c *exportCore) Write(e zapcore.Entry, fields []zapcore.Field) error {
	// Defence in depth: even if a caller bypasses Check, DEBUG is refused.
	if !c.Enabled(e.Level) {
		return nil
	}
	attrs := make([]attribute.KeyValue, 0, 3+len(c.fields)+len(fields))
	attrs = append(attrs,
		attribute.String(ExportAttrServiceName, serviceName),
		attribute.String(ExportAttrServiceVersion, serviceVersion),
		attribute.String(ExportAttrSeverity, e.Level.String()),
	)
	for _, f := range c.fields {
		if kv, ok := exportField(f); ok {
			attrs = append(attrs, kv)
		}
	}
	for _, f := range fields {
		if kv, ok := exportField(f); ok {
			attrs = append(attrs, kv)
		}
	}
	var rec otelLog.Record
	rec.SetBody(attribute.StringValue(e.Message))
	rec.SetSeverity(severityFor(e.Level))
	rec.SetSeverityText(e.Level.String())
	rec.SetObservedTimestamp(e.Time)
	rec.AddAttributes(attrs...)
	c.logger.Emit(context.Background(), rec)
	return nil
}

func (c *exportCore) Sync() error { return nil }

// exportField is the sole key conversion point. Unknown keys are dropped,
// so nothing outside the closed set can become an exported attribute.
func exportField(f zapcore.Field) (attribute.KeyValue, bool) {
	if _, ok := exportAttributeKeys[f.Key]; !ok {
		return attribute.KeyValue{}, false
	}
	switch f.Type {
	case zapcore.StringType:
		return attribute.String(f.Key, f.String), true
	case zapcore.Int64Type, zapcore.Int32Type:
		return attribute.Int64(f.Key, f.Integer), true
	case zapcore.BoolType:
		return attribute.Bool(f.Key, f.Integer == 1), true
	default:
		return attribute.KeyValue{}, false
	}
}

func severityFor(l zapcore.Level) otelLog.Severity {
	switch {
	case l >= zapcore.ErrorLevel:
		return otelLog.SeverityError
	case l >= zapcore.WarnLevel:
		return otelLog.SeverityWarn
	default:
		return otelLog.SeverityInfo
	}
}
