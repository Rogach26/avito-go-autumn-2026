package domainerror

import (
	"errors"
	"fmt"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	tripdomain "github.com/Rogach26/avito-go-autumn-2026/internal/domain/trip"
)

func TestToGRPC(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{name: "validation", err: &tripdomain.ValidationError{Field: "price", Reason: "negative"}, code: codes.InvalidArgument},
		{name: "not found", err: tripdomain.ErrTripNotFound, code: codes.NotFound},
		{name: "completed", err: tripdomain.ErrTripCompleted, code: codes.FailedPrecondition},
		{name: "driver busy", err: tripdomain.ErrDriverBusy, code: codes.AlreadyExists},
		{name: "wrapped", err: fmt.Errorf("get: %w", tripdomain.ErrTripNotFound), code: codes.NotFound},
		{name: "internal", err: errors.New("database details"), code: codes.Internal},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if code := status.Code(ToGRPC(test.err)); code != test.code {
				t.Fatalf("code = %s, want %s", code, test.code)
			}
		})
	}
}

func TestToGRPCInternalSanitizesAndKeepsCause(t *testing.T) {
	t.Parallel()
	cause := errors.New("database details")

	err := ToGRPC(cause)

	if got := status.Code(err); got != codes.Internal {
		t.Fatalf("code = %s, want %s", got, codes.Internal)
	}
	if got := status.Convert(err).Message(); got != internalMessage {
		t.Fatalf("message = %q, want %q", got, internalMessage)
	}
	if !errors.Is(err, cause) {
		t.Fatal("internal error does not unwrap to its cause")
	}
}
