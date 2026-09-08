package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------

// installObserverLogger swaps the package logger for a zap observer
// core and returns the captured logs handle. The caller must
// restore the previous logger (returned) when done. The observer
// core lives inside the zap module itself (zaptest/observer), so
// no new dependency is introduced — license-first holds.
func installObserverLogger(t *testing.T) (*observer.ObservedLogs, func()) {
	t.Helper()
	prev := log
	core, logs := observer.New(zapcore.DebugLevel)
	log = zap.New(core)
	return logs, func() { log = prev }
}

// newRecoveryApp builds a Fiber app with Recovery() wired first
// (the position the shutdown slice will use: app.Use(Recovery()))
// plus a panicking route and a healthy route. Hermetic: served via
// app.Test, no network.
func newRecoveryApp() *fiber.App {
	app := fiber.New()
	app.Use(Recovery())
	app.Get("/panic", func(_ fiber.Ctx) error {
		panic("boom-test-panic-value-must-not-leak")
	})
	app.Get("/ok", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok"})
	})
	return app
}

// errorEnvelope is the fixed 500 body the contract requires.
type errorEnvelope struct {
	Status string `json:"status"`
	Error  string `json:"error"`
}

// stubServerStream is a minimal grpc.ServerStream for direct
// interceptor invocation (no bufconn, no network). Only Context is
// overridden; the embedded nil interface is never touched on the
// paths these tests exercise.
type stubServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *stubServerStream) Context() context.Context { return s.ctx }

// panicRecvStream panics inside RecvMsg so the test can prove the
// Recv/Send-path wrapper contains it.
type panicRecvStream struct {
	stubServerStream
}

func (s *panicRecvStream) RecvMsg(_ any) error { panic("recv-boom") }

// panicSendStream panics inside SendMsg, symmetric with RecvMsg.
type panicSendStream struct {
	stubServerStream
}

func (s *panicSendStream) SendMsg(_ any) error { panic("send-boom") }

// ---------------------------------------------------------------------
// HTTP: panic → fixed 500 JSON, server stays up (per-request isolation)
// ---------------------------------------------------------------------

// TestRecoveryHTTPPanicReturns500AndServerStaysUp is the core Fiber
// v3 semantics pin: a panicking handler yields the fixed JSON 500
// envelope (no panic value, no stack in the body) AND the very next
// request on the same app succeeds — proving the recover is
// per-request and the app is not wedged by the panic.
func TestRecoveryHTTPPanicReturns500AndServerStaysUp(t *testing.T) {
	logs, restore := installObserverLogger(t)
	defer restore()

	app := newRecoveryApp()

	resp, err := app.Test(httptest.NewRequest("GET", "/panic", nil))
	if err != nil {
		t.Fatalf("app.Test(/panic): %v", err)
	}
	if resp.StatusCode != fiber.StatusInternalServerError {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 500; body: %s", resp.StatusCode, string(body))
	}
	raw, _ := io.ReadAll(resp.Body)
	var got errorEnvelope
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode 500 body: %v; raw: %s", err, string(raw))
	}
	if got.Status != "error" || got.Error != "internal error" {
		t.Errorf("envelope = %+v, want {status:error error:internal error}", got)
	}
	if strings.Contains(string(raw), "boom-test-panic-value-must-not-leak") {
		t.Errorf("500 body leaks panic value: %s", string(raw))
	}
	if strings.Contains(string(raw), "goroutine") {
		t.Errorf("500 body leaks stack: %s", string(raw))
	}

	// Stack-log assertion: exactly one error entry carrying the
	// panic value; the stack goes to the log, not the body.
	if logs.Len() != 1 {
		t.Fatalf("log entries = %d, want 1", logs.Len())
	}
	entry := logs.All()[0]
	if entry.Message != "panic recovered in HTTP handler" {
		t.Errorf("log message = %q, want %q", entry.Message, "panic recovered in HTTP handler")
	}
	foundStack := false
	for _, f := range entry.Context {
		if f.Key == "stack" && f.Type == zapcore.StringType && strings.Contains(f.String, "goroutine") {
			foundStack = true
		}
	}
	if !foundStack {
		t.Errorf("log entry missing stack field with goroutine trace; fields: %v", entry.Context)
	}

	// Per-request isolation: the next request on the same app
	// must succeed — the panic did not wedge the server.
	resp2, err := app.Test(httptest.NewRequest("GET", "/ok", nil))
	if err != nil {
		t.Fatalf("app.Test(/ok): %v", err)
	}
	if resp2.StatusCode != fiber.StatusOK {
		body, _ := io.ReadAll(resp2.Body)
		t.Fatalf("/ok status = %d, want 200; body: %s", resp2.StatusCode, string(body))
	}

	// And a repeat panic is contained again (recovery is not
	// one-shot).
	resp3, err := app.Test(httptest.NewRequest("GET", "/panic", nil))
	if err != nil {
		t.Fatalf("app.Test(/panic repeat): %v", err)
	}
	if resp3.StatusCode != fiber.StatusInternalServerError {
		t.Errorf("repeat /panic status = %d, want 500", resp3.StatusCode)
	}
}

// TestRecoveryHTTPNonPanickingPassesThrough pins the unwrapped
// path: with Recovery() installed, a healthy handler's own status
// and body pass through untouched.
func TestRecoveryHTTPNonPanickingPassesThrough(t *testing.T) {
	app := fiber.New()
	app.Use(Recovery())
	app.Get("/teapot", func(c fiber.Ctx) error {
		return c.Status(fiber.StatusTeapot).JSON(fiber.Map{"status": "teapot"})
	})

	resp, err := app.Test(httptest.NewRequest("GET", "/teapot", nil))
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != fiber.StatusTeapot {
		t.Errorf("status = %d, want 418", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------
// gRPC unary: panic → codes.Internal; healthy → passthrough
// ---------------------------------------------------------------------

// TestUnaryRecoveryInterceptorPanicsToInternal invokes the
// interceptor directly with a panicking handler (no bufconn, no
// network): the panic must surface as codes.Internal with the
// generic message, and the stack must be logged.
func TestUnaryRecoveryInterceptorPanicsToInternal(t *testing.T) {
	logs, restore := installObserverLogger(t)
	defer restore()

	interceptor := UnaryRecoveryInterceptor()
	_, err := interceptor(
		context.Background(),
		"req",
		&grpc.UnaryServerInfo{FullMethod: "/test.Test/Unary"},
		func(_ context.Context, _ any) (any, error) {
			panic("unary-boom-must-not-leak")
		},
	)
	if err == nil {
		t.Fatal("want error, got nil")
	}
	if got := status.Code(err); got != codes.Internal {
		t.Errorf("code = %v, want %v", got, codes.Internal)
	}
	if msg := status.Convert(err).Message(); msg != "internal error" {
		t.Errorf("message = %q, want %q", msg, "internal error")
	}
	if strings.Contains(err.Error(), "unary-boom-must-not-leak") {
		t.Errorf("wire error leaks panic value: %v", err)
	}
	if logs.Len() != 1 {
		t.Fatalf("log entries = %d, want 1", logs.Len())
	}
}

// TestUnaryRecoveryInterceptorPassesThrough pins the unwrapped
// path: a non-panicking handler's response and error flow through
// unchanged and nothing is logged.
func TestUnaryRecoveryInterceptorPassesThrough(t *testing.T) {
	logs, restore := installObserverLogger(t)
	defer restore()

	interceptor := UnaryRecoveryInterceptor()
	resp, err := interceptor(
		context.Background(),
		"req",
		&grpc.UnaryServerInfo{FullMethod: "/test.Test/Unary"},
		func(_ context.Context, req any) (any, error) {
			return "echo:" + req.(string), nil
		},
	)
	if err != nil {
		t.Fatalf("handler err = %v, want nil", err)
	}
	if resp != "echo:req" {
		t.Errorf("resp = %v, want %q", resp, "echo:req")
	}
	if logs.Len() != 0 {
		t.Errorf("log entries = %d, want 0 on healthy path", logs.Len())
	}
}

// ---------------------------------------------------------------------
// gRPC stream: handler panic → Internal; Recv/Send panic → Internal
// ---------------------------------------------------------------------

// TestStreamRecoveryInterceptorPanicsToInternal invokes the stream
// interceptor directly with a panicking handler: codes.Internal,
// generic message, stack logged.
func TestStreamRecoveryInterceptorPanicsToInternal(t *testing.T) {
	logs, restore := installObserverLogger(t)
	defer restore()

	interceptor := StreamRecoveryInterceptor()
	ss := &stubServerStream{ctx: context.Background()}
	err := interceptor(
		nil,
		ss,
		&grpc.StreamServerInfo{FullMethod: "/test.Test/Stream"},
		func(_ any, _ grpc.ServerStream) error {
			panic("stream-boom-must-not-leak")
		},
	)
	if err == nil {
		t.Fatal("want error, got nil")
	}
	if got := status.Code(err); got != codes.Internal {
		t.Errorf("code = %v, want %v", got, codes.Internal)
	}
	if msg := status.Convert(err).Message(); msg != "internal error" {
		t.Errorf("message = %q, want %q", msg, "internal error")
	}
	if logs.Len() != 1 {
		t.Fatalf("log entries = %d, want 1", logs.Len())
	}
}

// TestStreamRecoveryInterceptorPassesThrough pins the unwrapped
// stream path: a healthy handler returns nil and nothing is
// logged. The handler also exercises SendMsg/RecvMsg plumbing by
// asserting it received the wrapped (non-nil) stream.
func TestStreamRecoveryInterceptorPassesThrough(t *testing.T) {
	logs, restore := installObserverLogger(t)
	defer restore()

	interceptor := StreamRecoveryInterceptor()
	ss := &stubServerStream{ctx: context.Background()}
	var sawStream grpc.ServerStream
	err := interceptor(
		nil,
		ss,
		&grpc.StreamServerInfo{FullMethod: "/test.Test/Stream"},
		func(_ any, stream grpc.ServerStream) error {
			sawStream = stream
			return nil
		},
	)
	if err != nil {
		t.Fatalf("handler err = %v, want nil", err)
	}
	if sawStream == nil {
		t.Error("handler received nil stream")
	}
	if logs.Len() != 0 {
		t.Errorf("log entries = %d, want 0 on healthy path", logs.Len())
	}
}

// TestStreamRecoveryWrapsRecvSendPanics pins the Recv/Send-path
// containment: panics raised inside the underlying stream's
// RecvMsg/SendMsg are converted to codes.Internal instead of
// propagating past the interceptor.
func TestStreamRecoveryWrapsRecvSendPanics(t *testing.T) {
	_, restore := installObserverLogger(t)
	defer restore()

	ctx := context.Background()

	wRecv := &recoveryWrappedStream{ServerStream: &panicRecvStream{stubServerStream{ctx: ctx}}}
	if err := wRecv.RecvMsg(nil); status.Code(err) != codes.Internal {
		t.Errorf("RecvMsg panic: code = %v, want %v", status.Code(err), codes.Internal)
	}

	wSend := &recoveryWrappedStream{ServerStream: &panicSendStream{stubServerStream{ctx: ctx}}}
	if err := wSend.SendMsg(nil); status.Code(err) != codes.Internal {
		t.Errorf("SendMsg panic: code = %v, want %v", status.Code(err), codes.Internal)
	}
}
