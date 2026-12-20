package tripcommands

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
	"github.com/Rogach26/avito-go-autumn-2026/internal/usecase/trip/createcommand"
)

type commandCoordinates struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

type createTripCommand struct {
	CommandID  uuid.UUID           `json:"command_id"`
	UserID     uuid.UUID           `json:"user_id"`
	DriverID   uuid.UUID           `json:"driver_id"`
	StartPoint *commandCoordinates `json:"start_point"`
	EndPoint   *commandCoordinates `json:"end_point"`
	Price      *int64              `json:"price"`
	IssuedAt   time.Time           `json:"issued_at"`
}

type Handler struct {
	useCase  createCommandUseCase
	dlq      dlqWriter
	dlqTopic string
	metrics  metrics
	logger   *slog.Logger
	tracer   trace.Tracer
}

func NewHandler(
	useCase createCommandUseCase,
	dlq dlqWriter,
	dlqTopic string,
	metrics metrics,
	logger *slog.Logger,
	tracerProvider trace.TracerProvider,
) *Handler {
	return &Handler{
		useCase:  useCase,
		dlq:      dlq,
		dlqTopic: dlqTopic,
		metrics:  metrics,
		logger:   logger,
		tracer:   tracerProvider.Tracer("trip-service/consumer/tripcommands"),
	}
}

func (h *Handler) Process(ctx context.Context, record *kgo.Record) error {
	command, err := decodeCommand(record.Value)
	if err != nil {
		return h.sendToDLQ(ctx, record, "decode_error", err)
	}

	_, result, err := h.useCase.Execute(ctx, command.CommandID, model.CreateTripRequest{
		UserID:   command.UserID,
		DriverID: command.DriverID,
		StartPoint: model.Coordinates{
			Latitude:  *command.StartPoint.Latitude,
			Longitude: *command.StartPoint.Longitude,
		},
		EndPoint: model.Coordinates{
			Latitude:  *command.EndPoint.Latitude,
			Longitude: *command.EndPoint.Longitude,
		},
		Price: *command.Price,
	})
	if err != nil {
		return h.sendToDLQ(ctx, record, "processing_error", err)
	}
	if result == createcommand.ResultDuplicate {
		h.metrics.CommandConsumed(ctx, "duplicate")
		return nil
	}
	h.metrics.CommandConsumed(ctx, "ok")
	return nil
}

func decodeCommand(value []byte) (createTripCommand, error) {
	var command createTripCommand
	if err := json.Unmarshal(value, &command); err != nil {
		return createTripCommand{}, fmt.Errorf("decode create trip command: %w", err)
	}
	if command.CommandID == uuid.Nil {
		return createTripCommand{}, fmt.Errorf("decode create trip command: command_id is required")
	}
	if command.UserID == uuid.Nil {
		return createTripCommand{}, fmt.Errorf("decode create trip command: user_id is required")
	}
	if command.DriverID == uuid.Nil {
		return createTripCommand{}, fmt.Errorf("decode create trip command: driver_id is required")
	}
	if command.StartPoint == nil {
		return createTripCommand{}, fmt.Errorf("decode create trip command: start_point is required")
	}
	if command.StartPoint.Latitude == nil {
		return createTripCommand{}, fmt.Errorf("decode create trip command: start_point.latitude is required")
	}
	if command.StartPoint.Longitude == nil {
		return createTripCommand{}, fmt.Errorf("decode create trip command: start_point.longitude is required")
	}
	if command.EndPoint == nil {
		return createTripCommand{}, fmt.Errorf("decode create trip command: end_point is required")
	}
	if command.EndPoint.Latitude == nil {
		return createTripCommand{}, fmt.Errorf("decode create trip command: end_point.latitude is required")
	}
	if command.EndPoint.Longitude == nil {
		return createTripCommand{}, fmt.Errorf("decode create trip command: end_point.longitude is required")
	}
	if command.Price == nil {
		return createTripCommand{}, fmt.Errorf("decode create trip command: price is required")
	}
	if command.IssuedAt.IsZero() {
		return createTripCommand{}, fmt.Errorf("decode create trip command: issued_at is required")
	}
	return command, nil
}

func (h *Handler) sendToDLQ(ctx context.Context, record *kgo.Record, reason string, processingError error) error {
	headers := record.Headers
	headers = append(headers,
		kgo.RecordHeader{Key: "dlq.reason", Value: []byte(reason)},
		kgo.RecordHeader{Key: "dlq.error", Value: []byte(processingError.Error())},
		kgo.RecordHeader{Key: "dlq.original_topic", Value: []byte(record.Topic)},
		kgo.RecordHeader{Key: "dlq.original_partition", Value: []byte(strconv.FormatInt(int64(record.Partition), 10))},
		kgo.RecordHeader{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(record.Offset, 10))},
		kgo.RecordHeader{Key: "dlq.occurred_at", Value: []byte(time.Now().UTC().Format(time.RFC3339))},
	)
	ctx, span := h.tracer.Start(
		ctx,
		"publish "+h.dlqTopic,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.destination.name", h.dlqTopic),
			attribute.String("messaging.operation.name", "publish"),
		),
	)
	defer span.End()

	startedAt := time.Now()
	err := h.dlq.Write(ctx, &kgo.Record{
		Topic:   h.dlqTopic,
		Key:     record.Key,
		Value:   record.Value,
		Headers: headers,
	})
	h.metrics.PublishFinished(ctx, h.dlqTopic, time.Since(startedAt))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("publish command to DLQ: %w", err)
	}

	h.metrics.CommandConsumed(ctx, "dlq")
	h.logger.ErrorContext(ctx, "trip command sent to DLQ",
		"topic", record.Topic,
		"partition", record.Partition,
		"offset", record.Offset,
		"reason", reason,
		"error", processingError,
	)
	return nil
}
