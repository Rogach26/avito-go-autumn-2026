package domainerror

import (
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	tripdomain "github.com/Rogach26/avito-go-autumn-2026/internal/domain/trip"
)

const internalMessage = "internal error"

var ErrRequestRequired = status.Error(codes.InvalidArgument, "request is required")

type internalError struct {
	cause error
}

func (e *internalError) Error() string {
	return e.GRPCStatus().Err().Error()
}

func (e *internalError) Unwrap() error {
	return e.cause
}

func (e *internalError) GRPCStatus() *status.Status {
	return status.New(codes.Internal, internalMessage)
}

func ToGRPC(err error) error {
	var validationError *tripdomain.ValidationError
	switch {
	case errors.As(err, &validationError):
		return status.Error(codes.InvalidArgument, "invalid request")
	case errors.Is(err, tripdomain.ErrTripNotFound):
		return status.Error(codes.NotFound, "trip not found")
	case errors.Is(err, tripdomain.ErrTripCompleted):
		return status.Error(codes.FailedPrecondition, "trip completed")
	case errors.Is(err, tripdomain.ErrDriverBusy):
		return status.Error(codes.AlreadyExists, "driver busy")
	default:
		return &internalError{cause: err}
	}
}

func InvalidArgument(err error) error {
	return status.Error(codes.InvalidArgument, err.Error())
}
