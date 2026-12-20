package finish_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	tripdomain "github.com/Rogach26/avito-go-autumn-2026/internal/domain/trip"
	tripv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/trip/v1"
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/finish"
	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

func TestHandleSuccess(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	useCase := NewMocktripUseCase(ctrl)
	finishedAt := time.Now().UTC()
	trip := model.Trip{
		ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(),
		Status: model.TripStatusCompleted, StartedAt: finishedAt.Add(-time.Minute), FinishedAt: &finishedAt,
	}
	useCase.EXPECT().Execute(gomock.Any(), trip.ID).Return(trip, nil)

	response, err := finish.NewHandler(useCase).Handle(t.Context(), &tripv1.FinishTripRequest{TripId: trip.ID.String()})
	if err != nil || response.GetId() != trip.ID.String() {
		t.Fatalf("Handle() = (%v, %v)", response, err)
	}
}

func TestHandleErrors(t *testing.T) {
	t.Parallel()

	tripID := uuid.New()
	tests := []struct {
		name       string
		request    *tripv1.FinishTripRequest
		useCaseErr error
		code       codes.Code
	}{
		{name: "invalid request", code: codes.InvalidArgument},
		{name: "not found", request: &tripv1.FinishTripRequest{TripId: tripID.String()}, useCaseErr: tripdomain.ErrTripNotFound, code: codes.NotFound},
		{name: "completed", request: &tripv1.FinishTripRequest{TripId: tripID.String()}, useCaseErr: tripdomain.ErrTripCompleted, code: codes.FailedPrecondition},
		{name: "internal", request: &tripv1.FinishTripRequest{TripId: tripID.String()}, useCaseErr: errors.New("database unavailable"), code: codes.Internal},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctrl := gomock.NewController(t)
			useCase := NewMocktripUseCase(ctrl)
			if test.request != nil {
				useCase.EXPECT().Execute(gomock.Any(), tripID).Return(model.Trip{}, test.useCaseErr)
			}

			_, err := finish.NewHandler(useCase).Handle(t.Context(), test.request)
			if code := status.Code(err); code != test.code {
				t.Fatalf("code = %s, want %s", code, test.code)
			}
		})
	}
}
