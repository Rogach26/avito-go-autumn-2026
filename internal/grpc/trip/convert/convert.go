package convert

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	tripv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/trip/v1"
	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

func CreateTripRequestFromProto(request *tripv1.CreateTripRequest) (model.CreateTripRequest, error) {
	userID, err := uuid.Parse(request.GetUserId())
	if err != nil {
		return model.CreateTripRequest{}, fmt.Errorf("user_id: %w", err)
	}
	driverID, err := uuid.Parse(request.GetDriverId())
	if err != nil {
		return model.CreateTripRequest{}, fmt.Errorf("driver_id: %w", err)
	}
	startPoint, err := coordinatesFromProto(request.GetStartPoint(), "start_point")
	if err != nil {
		return model.CreateTripRequest{}, err
	}
	endPoint, err := coordinatesFromProto(request.GetEndPoint(), "end_point")
	if err != nil {
		return model.CreateTripRequest{}, err
	}
	if request.Price == nil {
		return model.CreateTripRequest{}, errors.New("price is required")
	}
	return model.CreateTripRequest{
		UserID:     userID,
		DriverID:   driverID,
		StartPoint: startPoint,
		EndPoint:   endPoint,
		Price:      request.GetPrice(),
	}, nil
}

func AddPositionRequestFromProto(request *tripv1.AddPositionRequest) (model.CreateTripPositionRequest, error) {
	tripID, err := ParseTripID(request.GetTripId())
	if err != nil {
		return model.CreateTripPositionRequest{}, err
	}
	point, err := coordinatesFromProto(request.GetCoordinates(), "coordinates")
	if err != nil {
		return model.CreateTripPositionRequest{}, err
	}
	recordedAt, err := requiredTimeFromProto(request.GetRecordedAt(), "recorded_at")
	if err != nil {
		return model.CreateTripPositionRequest{}, err
	}
	return model.CreateTripPositionRequest{
		TripID:      tripID,
		Coordinates: point,
		RecordedAt:  recordedAt,
	}, nil
}

func ParseTripID(value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, fmt.Errorf("trip_id: %w", err)
	}
	return id, nil
}

func TripToProto(trip model.Trip) *tripv1.Trip {
	return &tripv1.Trip{
		Id:             trip.ID.String(),
		UserId:         trip.UserID.String(),
		DriverId:       trip.DriverID.String(),
		StartPoint:     coordinatesToProto(trip.StartPoint),
		EndPoint:       coordinatesToProto(trip.EndPoint),
		Price:          trip.Price,
		Status:         tripStatusToProto(trip.Status),
		StartedAt:      timeToProto(&trip.StartedAt),
		FinishedAt:     timeToProto(trip.FinishedAt),
		LastPositionAt: timeToProto(trip.LastPositionAt),
	}
}

func tripFromProto(trip *tripv1.Trip) (model.Trip, error) {
	if trip == nil {
		return model.Trip{}, errors.New("trip is required")
	}
	id, err := uuid.Parse(trip.GetId())
	if err != nil {
		return model.Trip{}, fmt.Errorf("id: %w", err)
	}
	userID, err := uuid.Parse(trip.GetUserId())
	if err != nil {
		return model.Trip{}, fmt.Errorf("user_id: %w", err)
	}
	driverID, err := uuid.Parse(trip.GetDriverId())
	if err != nil {
		return model.Trip{}, fmt.Errorf("driver_id: %w", err)
	}
	startPoint, err := coordinatesFromProto(trip.GetStartPoint(), "start_point")
	if err != nil {
		return model.Trip{}, err
	}
	endPoint, err := coordinatesFromProto(trip.GetEndPoint(), "end_point")
	if err != nil {
		return model.Trip{}, err
	}
	status, err := tripStatusFromProto(trip.GetStatus())
	if err != nil {
		return model.Trip{}, err
	}
	startedAt, err := requiredTimeFromProto(trip.GetStartedAt(), "started_at")
	if err != nil {
		return model.Trip{}, err
	}
	finishedAt, err := optionalTimeFromProto(trip.GetFinishedAt(), "finished_at")
	if err != nil {
		return model.Trip{}, err
	}
	lastPositionAt, err := optionalTimeFromProto(trip.GetLastPositionAt(), "last_position_at")
	if err != nil {
		return model.Trip{}, err
	}
	return model.Trip{
		ID:             id,
		UserID:         userID,
		DriverID:       driverID,
		StartPoint:     startPoint,
		EndPoint:       endPoint,
		Price:          trip.GetPrice(),
		Status:         status,
		StartedAt:      startedAt,
		FinishedAt:     finishedAt,
		LastPositionAt: lastPositionAt,
	}, nil
}

func PositionToProto(position model.TripPosition) *tripv1.Position {
	return &tripv1.Position{
		Id:          position.ID,
		TripId:      position.TripID.String(),
		Coordinates: coordinatesToProto(position.Coordinates),
		RecordedAt:  timeToProto(&position.RecordedAt),
	}
}

func positionFromProto(position *tripv1.Position) (model.TripPosition, error) {
	if position == nil {
		return model.TripPosition{}, errors.New("position is required")
	}
	tripID, err := ParseTripID(position.GetTripId())
	if err != nil {
		return model.TripPosition{}, err
	}
	point, err := coordinatesFromProto(position.GetCoordinates(), "coordinates")
	if err != nil {
		return model.TripPosition{}, err
	}
	recordedAt, err := requiredTimeFromProto(position.GetRecordedAt(), "recorded_at")
	if err != nil {
		return model.TripPosition{}, err
	}
	return model.TripPosition{
		ID:          position.GetId(),
		TripID:      tripID,
		Coordinates: point,
		RecordedAt:  recordedAt,
	}, nil
}

func coordinatesToProto(coordinates model.Coordinates) *tripv1.Coordinates {
	return &tripv1.Coordinates{
		Latitude:  proto.Float64(coordinates.Latitude),
		Longitude: proto.Float64(coordinates.Longitude),
	}
}

func coordinatesFromProto(value *tripv1.Coordinates, field string) (model.Coordinates, error) {
	if value == nil {
		return model.Coordinates{}, fmt.Errorf("%s is required", field)
	}
	if value.Latitude == nil {
		return model.Coordinates{}, fmt.Errorf("%s.latitude is required", field)
	}
	if value.Longitude == nil {
		return model.Coordinates{}, fmt.Errorf("%s.longitude is required", field)
	}
	return model.Coordinates{Latitude: value.GetLatitude(), Longitude: value.GetLongitude()}, nil
}

func tripStatusToProto(status model.TripStatus) tripv1.TripStatus {
	switch status {
	case model.TripStatusActive:
		return tripv1.TripStatus_TRIP_STATUS_ACTIVE
	case model.TripStatusCompleted:
		return tripv1.TripStatus_TRIP_STATUS_COMPLETED
	default:
		return tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED
	}
}

func tripStatusFromProto(status tripv1.TripStatus) (model.TripStatus, error) {
	switch status {
	case tripv1.TripStatus_TRIP_STATUS_ACTIVE:
		return model.TripStatusActive, nil
	case tripv1.TripStatus_TRIP_STATUS_COMPLETED:
		return model.TripStatusCompleted, nil
	default:
		return "", errors.New("status is unspecified or unknown")
	}
}

func timeToProto(value *time.Time) *timestamppb.Timestamp {
	if value == nil || value.IsZero() {
		return nil
	}
	return timestamppb.New(*value)
}

func requiredTimeFromProto(value *timestamppb.Timestamp, field string) (time.Time, error) {
	if value == nil {
		return time.Time{}, fmt.Errorf("%s is required", field)
	}
	if err := value.CheckValid(); err != nil {
		return time.Time{}, fmt.Errorf("%s: %w", field, err)
	}
	return value.AsTime(), nil
}

func optionalTimeFromProto(value *timestamppb.Timestamp, field string) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	parsed, err := requiredTimeFromProto(value, field)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}
