package middleware_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/middleware"
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/domainerror"
)

func TestLoggingInternalErrorLogsCause(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	cause := errors.New("database unavailable")
	mappedError := domainerror.ToGRPC(cause)
	interceptor := middleware.Logging(logger)

	_, err := interceptor(
		context.Background(),
		nil,
		&grpc.UnaryServerInfo{FullMethod: "/trip.v1.TripService/GetTrip"},
		func(context.Context, any) (any, error) {
			return nil, mappedError
		},
	)
	if status.Code(err) != codes.Internal {
		t.Fatalf("code = %s, want %s", status.Code(err), codes.Internal)
	}

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("decode log: %v", err)
	}
	if got := record["level"]; got != slog.LevelError.String() {
		t.Fatalf("level = %v, want %s", got, slog.LevelError)
	}
	if got := record["status"]; got != codes.Internal.String() {
		t.Fatalf("status = %v, want %s", got, codes.Internal)
	}
	if got := record["error"]; got != cause.Error() {
		t.Fatalf("error = %v, want %q", got, cause.Error())
	}
}

func TestLoggingReportsRecoveredPanicOnce(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	logging := middleware.Logging(logger)
	recovery := middleware.Recover(logger)
	info := &grpc.UnaryServerInfo{FullMethod: "/tripgo.trip.v1.TripService/GetTrip"}

	_, err := logging(t.Context(), nil, info, func(ctx context.Context, request any) (any, error) {
		return recovery(ctx, request, info, func(context.Context, any) (any, error) {
			panic("handler panic")
		})
	})
	if status.Code(err) != codes.Internal {
		t.Fatalf("code = %s, want %s", status.Code(err), codes.Internal)
	}

	decoder := json.NewDecoder(&output)
	var panicLog, requestLog map[string]any
	if err := decoder.Decode(&panicLog); err != nil {
		t.Fatalf("decode panic log: %v", err)
	}
	stack, _ := panicLog["stack"].(string)
	if panicLog["level"] != slog.LevelError.String() || panicLog["msg"] != "panic recovered" || stack == "" {
		t.Fatalf("expected an error with the panic stack, got %v", panicLog)
	}
	if err := decoder.Decode(&requestLog); err != nil {
		t.Fatalf("decode request log: %v", err)
	}
	if requestLog["level"] != slog.LevelInfo.String() || requestLog["status"] != codes.Internal.String() {
		t.Fatalf("expected an info log with Internal status, got %v", requestLog)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		t.Fatalf("expected exactly two log entries, got decoder error %v", err)
	}
}
