// Package server provides HTTP+gRPC handlers for csprng/core.
//
// recovery.go is the TKT-054 recovery slice: per-request panic
// recovery for the Fiber HTTP adapter and the gRPC server. It is
// intentionally dependency-free beyond the stdlib plus the
// already-cleared zap/grpc rows in go.mod — no
// go-grpc-middleware import (that would need a license-policy row
// first). The shutdown slice (server.go owner) wires Recovery()
// via app.Use and the interceptors via grpc.ChainUnaryInterceptor
// / grpc.ChainStreamInterceptor; this file only exposes the
// constructors with the exact contract names.
package server

import (
	"context"
	"runtime/debug"

	"github.com/gofiber/fiber/v3"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// recoveryLogger returns the package logger, falling back to a
// no-op logger when server.Run has not initialised it (unit tests
// and hermetic harnesses construct apps without calling Run).
// The fallback keeps the middleware safe to use before the
// production logger exists instead of nil-panicking inside the
// recover path — which would defeat the purpose of recovery.
func recoveryLogger() *zap.Logger {
	if log != nil {
		return log
	}
	return zap.NewNop()
}

// Recovery returns a Fiber middleware that converts a downstream
// handler panic into a JSON 500 envelope instead of killing the
// worker/connection.
//
// The deferred recover lives inside the returned handler closure,
// so it is per-request: a panic on one request is contained and
// the app serves the next request normally (the test proves this
// with panic → 500 followed by a 200 on the same app, which pins
// Fiber v3's per-request panic propagation).
//
// The response body is a fixed envelope — the panic value and the
// stack never leave the process boundary (they go to the zap log
// only), so an attacker cannot fingerprint internals from the
// 500 body.
func Recovery() fiber.Handler {
	return func(c fiber.Ctx) (err error) {
		defer func() {
			if r := recover(); r != nil {
				recoveryLogger().Error("panic recovered in HTTP handler",
					zap.Any("panic", r),
					zap.String("stack", string(debug.Stack())),
					zap.String("method", c.Method()),
					zap.String("path", c.Path()),
				)
				err = c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
					"status": "error",
					"error":  "internal error",
				})
			}
		}()
		return c.Next()
	}
}

// UnaryRecoveryInterceptor returns a gRPC unary server interceptor
// that converts a handler panic into a codes.Internal status error
// instead of propagating the panic up the gRPC server (which would
// kill the connection). The panic value and stack are zap-logged;
// the wire error carries only the generic "internal error" message
// so internals never leak to the caller.
func UnaryRecoveryInterceptor() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if r := recover(); r != nil {
				method := ""
				if info != nil {
					method = info.FullMethod
				}
				recoveryLogger().Error("panic recovered in gRPC unary handler",
					zap.Any("panic", r),
					zap.String("stack", string(debug.Stack())),
					zap.String("method", method),
				)
				resp = nil
				err = status.Error(codes.Internal, "internal error")
			}
		}()
		return handler(ctx, req)
	}
}

// recoveryWrappedStream guards the Recv/Send path: a panic inside
// the underlying stream's RecvMsg/SendMsg (e.g. a faulty codec or
// transport) is converted to a codes.Internal error instead of
// propagating. The handler-path panic is caught by the
// StreamRecoveryInterceptor's own deferred recover; this wrapper
// covers panics raised outside the handler frame on the stream
// methods themselves.
type recoveryWrappedStream struct {
	grpc.ServerStream
}

// RecvMsg recovers a panic from the underlying stream into a
// codes.Internal error. Named return + deferred recover is the
// mechanism: without it the panic would unwind past the
// interceptor.
func (w *recoveryWrappedStream) RecvMsg(m any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			recoveryLogger().Error("panic recovered in gRPC stream RecvMsg",
				zap.Any("panic", r),
				zap.String("stack", string(debug.Stack())),
			)
			err = status.Error(codes.Internal, "internal error")
		}
	}()
	return w.ServerStream.RecvMsg(m)
}

// SendMsg recovers a panic from the underlying stream into a
// codes.Internal error, symmetric with RecvMsg.
func (w *recoveryWrappedStream) SendMsg(m any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			recoveryLogger().Error("panic recovered in gRPC stream SendMsg",
				zap.Any("panic", r),
				zap.String("stack", string(debug.Stack())),
			)
			err = status.Error(codes.Internal, "internal error")
		}
	}()
	return w.ServerStream.SendMsg(m)
}

// StreamRecoveryInterceptor returns a gRPC stream server
// interceptor that converts a handler panic into a codes.Internal
// status error. The handler runs against a recoveryWrappedStream
// so panics on the Recv/Send path are likewise contained. The
// panic value and stack are zap-logged; the wire error carries
// only the generic message.
func StreamRecoveryInterceptor() grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
		defer func() {
			if r := recover(); r != nil {
				method := ""
				if info != nil {
					method = info.FullMethod
				}
				recoveryLogger().Error("panic recovered in gRPC stream handler",
					zap.Any("panic", r),
					zap.String("stack", string(debug.Stack())),
					zap.String("method", method),
				)
				err = status.Error(codes.Internal, "internal error")
			}
		}()
		return handler(srv, &recoveryWrappedStream{ServerStream: ss})
	}
}
