package addposition_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	tripdomain "github.com/Rogach26/avito-go-autumn-2026/internal/domain/trip"
	tripv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/trip/v1"
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/addposition"
	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

func TestHandleSuccess(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	useCase := NewMockpositionUseCase(ctrl)
	position := model.TripPosition{
		ID: 1, TripID: uuid.New(),
		Coordinates: model.Coordinates{Latitude: 55.8, Longitude: 37.7},
		RecordedAt:  time.Now().UTC(),
	}
	useCase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(position, nil)

	response, err := addposition.NewHandler(useCase).Handle(t.Context(), validRequest(position.TripID))
	if err != nil || response.GetId() != position.ID {
		t.Fatalf("Handle() = (%v, %v)", response, err)
	}
}

func TestHandleErrors(t *testing.T) {
	t.Parallel()

	tripID := uuid.New()
	missingLongitude := validRequest(tripID)
	missingLongitude.Coordinates.Longitude = nil
	tests := []struct {
		name       string
		request    *tripv1.AddPositionRequest
		useCaseErr error
		code       codes.Code
	}{
		{name: "invalid request", code: codes.InvalidArgument},
		{name: "missing longitude", request: missingLongitude, code: codes.InvalidArgument},
		{name: "not found", request: validRequest(tripID), useCaseErr: tripdomain.ErrTripNotFound, code: codes.NotFound},
		{name: "completed", request: validRequest(tripID), useCaseErr: tripdomain.ErrTripCompleted, code: codes.FailedPrecondition},
		{name: "internal", request: validRequest(tripID), useCaseErr: errors.New("database unavailable"), code: codes.Internal},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctrl := gomock.NewController(t)
			useCase := NewMockpositionUseCase(ctrl)
			if test.useCaseErr != nil {
				useCase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(model.TripPosition{}, test.useCaseErr)
			}

			_, err := addposition.NewHandler(useCase).Handle(t.Context(), test.request)
			if code := status.Code(err); code != test.code {
				t.Fatalf("code = %s, want %s", code, test.code)
			}
		})
	}
}

func validRequest(tripID uuid.UUID) *tripv1.AddPositionRequest {
	return &tripv1.AddPositionRequest{
		TripId:      tripID.String(),
		Coordinates: &tripv1.Coordinates{Latitude: proto.Float64(55.8), Longitude: proto.Float64(37.7)},
		RecordedAt:  timestamppb.Now(),
	}
}
