package create_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	tripdomain "github.com/Rogach26/avito-go-autumn-2026/internal/domain/trip"
	tripv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/trip/v1"
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/create"
	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

func TestHandleSuccess(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	useCase := NewMocktripUseCase(ctrl)
	trip := model.Trip{
		ID:         uuid.New(),
		UserID:     uuid.New(),
		DriverID:   uuid.New(),
		StartPoint: model.Coordinates{Latitude: 55.75, Longitude: 37.61},
		EndPoint:   model.Coordinates{Latitude: 59.93, Longitude: 30.31},
		Price:      1000,
		Status:     model.TripStatusActive,
		StartedAt:  time.Now().UTC(),
	}
	useCase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(trip, nil)

	response, err := create.NewHandler(useCase).Handle(t.Context(), validRequest(trip))
	if err != nil || response.GetId() != trip.ID.String() {
		t.Fatalf("Handle() = (%v, %v)", response, err)
	}
}

func TestHandleErrors(t *testing.T) {
	t.Parallel()

	missingPrice := validRequest(model.Trip{})
	missingPrice.Price = nil
	tests := []struct {
		name       string
		request    *tripv1.CreateTripRequest
		useCaseErr error
		code       codes.Code
	}{
		{name: "invalid request", code: codes.InvalidArgument},
		{name: "missing price", request: missingPrice, code: codes.InvalidArgument},
		{name: "driver busy", request: validRequest(model.Trip{}), useCaseErr: tripdomain.ErrDriverBusy, code: codes.AlreadyExists},
		{name: "internal", request: validRequest(model.Trip{}), useCaseErr: errors.New("database unavailable"), code: codes.Internal},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctrl := gomock.NewController(t)
			useCase := NewMocktripUseCase(ctrl)
			if test.useCaseErr != nil {
				useCase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(model.Trip{}, test.useCaseErr)
			}

			_, err := create.NewHandler(useCase).Handle(t.Context(), test.request)
			if code := status.Code(err); code != test.code {
				t.Fatalf("code = %s, want %s", code, test.code)
			}
		})
	}
}

func validRequest(trip model.Trip) *tripv1.CreateTripRequest {
	userID := trip.UserID
	if userID == uuid.Nil {
		userID = uuid.New()
	}
	driverID := trip.DriverID
	if driverID == uuid.Nil {
		driverID = uuid.New()
	}
	return &tripv1.CreateTripRequest{
		UserId:     userID.String(),
		DriverId:   driverID.String(),
		StartPoint: &tripv1.Coordinates{Latitude: proto.Float64(55.75), Longitude: proto.Float64(37.61)},
		EndPoint:   &tripv1.Coordinates{Latitude: proto.Float64(59.93), Longitude: proto.Float64(30.31)},
		Price:      proto.Int64(1000),
	}
}
