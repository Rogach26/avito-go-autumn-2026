package tripevents

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/mock/gomock"

	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

func TestPublishCompletedTrip(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	writer := NewMockwriter(ctrl)
	metrics := NewMockmetrics(ctrl)
	finishedAt := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	trip := model.Trip{
		ID:         uuid.New(),
		UserID:     uuid.New(),
		DriverID:   uuid.New(),
		Price:      1450,
		StartedAt:  finishedAt.Add(-18 * time.Minute),
		FinishedAt: &finishedAt,
	}
	var message *kgo.Record
	writer.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, written *kgo.Record) error {
			message = written
			return nil
		},
	)
	metrics.EXPECT().PublishFinished(gomock.Any(), "trip.events.v1", gomock.Any())
	metrics.EXPECT().EventPublished(gomock.Any(), eventTypeTripCompleted, "ok")
	producer := New(writer, metrics, noop.NewTracerProvider(), "trip.events.v1")

	publishStartedAt := time.Now()
	if err := producer.Publish(t.Context(), trip); err != nil {
		t.Fatalf("publish: %v", err)
	}
	publishFinishedAt := time.Now()
	if string(message.Key) != trip.ID.String() || message.Topic != "trip.events.v1" {
		t.Fatalf("unexpected message destination: %+v", message)
	}

	var event completedEvent
	if err := json.Unmarshal(message.Value, &event); err != nil {
		t.Fatalf("decode event: %v", err)
	}
	if event.EventID == uuid.Nil ||
		event.EventType != eventTypeTripCompleted ||
		event.TripID != trip.ID ||
		event.UserID != trip.UserID ||
		event.DriverID != trip.DriverID ||
		event.Price != trip.Price ||
		!event.StartedAt.Equal(trip.StartedAt) ||
		!event.FinishedAt.Equal(finishedAt) ||
		event.OccurredAt.Before(publishStartedAt) ||
		event.OccurredAt.After(publishFinishedAt) {
		t.Fatalf("unexpected event: %+v", event)
	}
	headers := make(map[string]string, len(message.Headers))
	for _, header := range message.Headers {
		headers[header.Key] = string(header.Value)
	}
	if headers["event_id"] != event.EventID.String() ||
		headers["event_type"] != eventTypeTripCompleted ||
		headers["content-type"] != "application/json" {
		t.Fatalf("unexpected headers: %+v", headers)
	}
}

func TestPublishFailureIsMeasured(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	writer := NewMockwriter(ctrl)
	metrics := NewMockmetrics(ctrl)
	finishedAt := time.Now()
	want := errors.New("broker unavailable")
	writer.EXPECT().Write(gomock.Any(), gomock.Any()).Return(want)
	metrics.EXPECT().PublishFinished(gomock.Any(), "trip.events.v1", gomock.Any())
	metrics.EXPECT().EventPublished(gomock.Any(), eventTypeTripCompleted, "error")
	producer := New(writer, metrics, noop.NewTracerProvider(), "trip.events.v1")

	err := producer.Publish(t.Context(), model.Trip{
		ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(), FinishedAt: &finishedAt,
	})
	if !errors.Is(err, want) {
		t.Fatalf("publish error = %v, want %v", err, want)
	}
}
