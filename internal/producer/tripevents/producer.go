package tripevents

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

const eventTypeTripCompleted = "trip.completed"

type completedEvent struct {
	EventID    uuid.UUID `json:"event_id"`
	EventType  string    `json:"event_type"`
	TripID     uuid.UUID `json:"trip_id"`
	UserID     uuid.UUID `json:"user_id"`
	DriverID   uuid.UUID `json:"driver_id"`
	Price      int64     `json:"price"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	OccurredAt time.Time `json:"occurred_at"`
}

type Producer struct {
	writer  writer
	metrics metrics
	topic   string
	tracer  trace.Tracer
}

func New(writer writer, metrics metrics, tracerProvider trace.TracerProvider, topic string) *Producer {
	return &Producer{
		writer:  writer,
		metrics: metrics,
		topic:   topic,
		tracer:  tracerProvider.Tracer("trip-service/producer/tripevents"),
	}
}

func (p *Producer) Publish(ctx context.Context, trip model.Trip) error {
	if trip.FinishedAt == nil {
		return fmt.Errorf("publish completed trip: finished_at is required")
	}

	eventID := uuid.New()
	body, err := json.Marshal(completedEvent{
		EventID:    eventID,
		EventType:  eventTypeTripCompleted,
		TripID:     trip.ID,
		UserID:     trip.UserID,
		DriverID:   trip.DriverID,
		Price:      trip.Price,
		StartedAt:  trip.StartedAt.UTC(),
		FinishedAt: trip.FinishedAt.UTC(),
		OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		return fmt.Errorf("encode completed trip event: %w", err)
	}

	ctx, span := p.tracer.Start(
		ctx,
		"publish "+p.topic,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.destination.name", p.topic),
			attribute.String("messaging.operation.name", "publish"),
		),
	)
	defer span.End()

	startedAt := time.Now()
	err = p.writer.Write(ctx, &kgo.Record{
		Topic: p.topic,
		Key:   []byte(trip.ID.String()),
		Value: body,
		Headers: []kgo.RecordHeader{
			{Key: "event_type", Value: []byte(eventTypeTripCompleted)},
			{Key: "event_id", Value: []byte(eventID.String())},
			{Key: "content-type", Value: []byte("application/json")},
		},
	})
	p.metrics.PublishFinished(ctx, p.topic, time.Since(startedAt))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		p.metrics.EventPublished(ctx, eventTypeTripCompleted, "error")
		return fmt.Errorf("publish completed trip event: %w", err)
	}
	p.metrics.EventPublished(ctx, eventTypeTripCompleted, "ok")
	return nil
}
