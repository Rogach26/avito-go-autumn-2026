package listpositions_test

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
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/listpositions"
	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

func TestHandleSuccess(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	useCase := NewMockpositionUseCase(ctrl)
	tripID := uuid.New()
	position := model.TripPosition{
		ID: 1, TripID: tripID,
		Coordinates: model.Coordinates{Latitude: 55.8, Longitude: 37.7},
		RecordedAt:  time.Now().UTC(),
	}
	useCase.EXPECT().Execute(gomock.Any(), tripID).Return([]model.TripPosition{position}, nil)

	response, err := listpositions.NewHandler(useCase).Handle(
		t.Context(),
		&tripv1.ListPositionsRequest{TripId: tripID.String()},
	)
	if err != nil || len(response.GetPositions()) != 1 || response.GetPositions()[0].GetId() != position.ID {
		t.Fatalf("Handle() = (%v, %v)", response, err)
	}
}

func TestHandleErrors(t *testing.T) {
	t.Parallel()

	tripID := uuid.New()
	tests := []struct {
		name       string
		request    *tripv1.ListPositionsRequest
		useCaseErr error
		code       codes.Code
	}{
		{name: "invalid request", code: codes.InvalidArgument},
		{name: "not found", request: &tripv1.ListPositionsRequest{TripId: tripID.String()}, useCaseErr: tripdomain.ErrTripNotFound, code: codes.NotFound},
		{name: "internal", request: &tripv1.ListPositionsRequest{TripId: tripID.String()}, useCaseErr: errors.New("database unavailable"), code: codes.Internal},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctrl := gomock.NewController(t)
			useCase := NewMockpositionUseCase(ctrl)
			if test.request != nil {
				useCase.EXPECT().Execute(gomock.Any(), tripID).Return(nil, test.useCaseErr)
			}

			_, err := listpositions.NewHandler(useCase).Handle(t.Context(), test.request)
			if code := status.Code(err); code != test.code {
				t.Fatalf("code = %s, want %s", code, test.code)
			}
		})
	}
}
