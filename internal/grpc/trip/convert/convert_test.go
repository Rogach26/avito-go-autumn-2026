package convert

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	tripv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/trip/v1"
	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

func TestTripRoundTrip(t *testing.T) {
	t.Parallel()
	finishedAt := time.Now().UTC().Truncate(time.Microsecond)
	lastPositionAt := finishedAt.Add(-time.Minute)
	original := model.Trip{
		ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(),
		StartPoint: model.Coordinates{Latitude: 1, Longitude: 2},
		EndPoint:   model.Coordinates{Latitude: 3, Longitude: 4},
		Price:      100, Status: model.TripStatusCompleted,
		StartedAt: finishedAt.Add(-time.Hour), FinishedAt: &finishedAt, LastPositionAt: &lastPositionAt,
	}
	converted, err := tripFromProto(TripToProto(original))
	if err != nil {
		t.Fatalf("convert trip: %v", err)
	}
	if converted.ID != original.ID || converted.Status != original.Status || !converted.FinishedAt.Equal(*original.FinishedAt) {
		t.Fatalf("converted trip = %+v, want %+v", converted, original)
	}
}

func TestTripToProtoZeroTimes(t *testing.T) {
	t.Parallel()
	proto := TripToProto(model.Trip{ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New()})
	if proto.GetStartedAt() != nil || proto.GetFinishedAt() != nil || proto.GetLastPositionAt() != nil {
		t.Fatalf("zero times must be nil: %+v", proto)
	}
}

func TestTripFromProtoOptionalTimes(t *testing.T) {
	t.Parallel()
	converted, err := tripFromProto(&tripv1.Trip{
		Id:         uuid.NewString(),
		UserId:     uuid.NewString(),
		DriverId:   uuid.NewString(),
		StartPoint: coordinatesToProto(model.Coordinates{}),
		EndPoint:   coordinatesToProto(model.Coordinates{}),
		Status:     tripv1.TripStatus_TRIP_STATUS_ACTIVE,
		StartedAt:  timestamppb.Now(),
	})
	if err != nil {
		t.Fatalf("convert trip: %v", err)
	}
	if converted.FinishedAt != nil || converted.LastPositionAt != nil {
		t.Fatalf("optional times must be nil: %+v", converted)
	}
}

func TestPositionRoundTrip(t *testing.T) {
	t.Parallel()
	original := model.TripPosition{
		ID:          1,
		TripID:      uuid.New(),
		Coordinates: model.Coordinates{Latitude: 1, Longitude: 2},
		RecordedAt:  time.Now().UTC().Truncate(time.Microsecond),
	}
	converted, err := positionFromProto(PositionToProto(original))
	if err != nil {
		t.Fatalf("convert position: %v", err)
	}
	if converted.ID != original.ID || converted.TripID != original.TripID || !converted.RecordedAt.Equal(original.RecordedAt) {
		t.Fatalf("converted position = %+v, want %+v", converted, original)
	}
}

func TestNilProtoModels(t *testing.T) {
	t.Parallel()
	if _, err := tripFromProto(nil); err == nil {
		t.Fatal("expected nil trip error")
	}
	if _, err := positionFromProto(nil); err == nil {
		t.Fatal("expected nil position error")
	}
}

func TestAddPositionRequestValidation(t *testing.T) {
	t.Parallel()
	_, err := AddPositionRequestFromProto(&tripv1.AddPositionRequest{
		TripId:      uuid.NewString(),
		Coordinates: coordinatesToProto(model.Coordinates{}),
		RecordedAt:  &timestamppb.Timestamp{Seconds: 253402300800},
	})
	if err == nil {
		t.Fatal("expected invalid timestamp error")
	}
}

func TestCreateTripRequestNilCoordinates(t *testing.T) {
	t.Parallel()
	_, err := CreateTripRequestFromProto(&tripv1.CreateTripRequest{UserId: uuid.NewString(), DriverId: uuid.NewString()})
	if err == nil {
		t.Fatal("expected coordinates error")
	}
}

func TestCreateTripRequestAcceptsExplicitZeroValues(t *testing.T) {
	t.Parallel()
	request := &tripv1.CreateTripRequest{
		UserId:     uuid.NewString(),
		DriverId:   uuid.NewString(),
		StartPoint: &tripv1.Coordinates{Latitude: proto.Float64(0), Longitude: proto.Float64(0)},
		EndPoint:   &tripv1.Coordinates{Latitude: proto.Float64(0), Longitude: proto.Float64(0)},
		Price:      proto.Int64(0),
	}
	data, err := proto.Marshal(request)
	if err != nil {
		t.Fatalf("encode request: %v", err)
	}
	var decoded tripv1.CreateTripRequest
	if err := proto.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode request: %v", err)
	}
	converted, err := CreateTripRequestFromProto(&decoded)
	if err != nil {
		t.Fatalf("convert request: %v", err)
	}
	if converted.Price != 0 || converted.StartPoint != (model.Coordinates{}) || converted.EndPoint != (model.Coordinates{}) {
		t.Fatalf("expected zero price and coordinates, got %+v", converted)
	}
}
