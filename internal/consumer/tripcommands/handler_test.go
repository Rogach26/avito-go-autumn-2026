package tripcommands

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/mock/gomock"

	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
	"github.com/Rogach26/avito-go-autumn-2026/internal/usecase/trip/createcommand"
)

const (
	testCommandsTopic = "trip.commands.v1"
	testDLQTopic      = "trip.commands.v1.dlq"
	latitudeField     = "latitude"
	longitudeField    = "longitude"
	priceField        = "price"
)

func TestHandlerProcessesValidCommand(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	creator := NewMockcreateCommandUseCase(ctrl)
	dlq := NewMockdlqWriter(ctrl)
	metrics := NewMockmetrics(ctrl)
	creator.EXPECT().Execute(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(model.Trip{}, createcommand.ResultCreated, nil)
	metrics.EXPECT().CommandConsumed(gomock.Any(), "ok")
	handler := newTestHandler(creator, dlq, metrics)

	if err := handler.Process(t.Context(), &kgo.Record{Value: validCommandJSON(t)}); err != nil {
		t.Fatalf("process: %v", err)
	}
}

func TestHandlerMarksDuplicate(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	creator := NewMockcreateCommandUseCase(ctrl)
	dlq := NewMockdlqWriter(ctrl)
	metrics := NewMockmetrics(ctrl)
	creator.EXPECT().Execute(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(model.Trip{}, createcommand.ResultDuplicate, nil)
	metrics.EXPECT().CommandConsumed(gomock.Any(), "duplicate")
	handler := newTestHandler(creator, dlq, metrics)

	if err := handler.Process(t.Context(), &kgo.Record{Value: validCommandJSON(t)}); err != nil {
		t.Fatalf("process: %v", err)
	}
}

func TestHandlerValidatesRequiredFields(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{name: "start point", mutate: func(command map[string]any) { delete(command, "start_point") }},
		{name: "end point", mutate: func(command map[string]any) { delete(command, "end_point") }},
		{name: "start latitude", mutate: func(command map[string]any) {
			delete(command["start_point"].(map[string]any), latitudeField)
		}},
		{name: "start longitude", mutate: func(command map[string]any) {
			delete(command["start_point"].(map[string]any), longitudeField)
		}},
		{name: "end latitude", mutate: func(command map[string]any) {
			delete(command["end_point"].(map[string]any), latitudeField)
		}},
		{name: "end longitude", mutate: func(command map[string]any) {
			delete(command["end_point"].(map[string]any), longitudeField)
		}},
		{name: "missing price", mutate: func(command map[string]any) { delete(command, priceField) }},
		{name: "null price", mutate: func(command map[string]any) { command[priceField] = nil }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctrl := gomock.NewController(t)
			creator := NewMockcreateCommandUseCase(ctrl)
			dlq := NewMockdlqWriter(ctrl)
			metrics := NewMockmetrics(ctrl)
			dlq.EXPECT().Write(gomock.Any(), gomock.Any()).Return(nil)
			metrics.EXPECT().PublishFinished(gomock.Any(), testDLQTopic, gomock.Any())
			metrics.EXPECT().CommandConsumed(gomock.Any(), "dlq")
			handler := newTestHandler(creator, dlq, metrics)
			command := validCommand()
			test.mutate(command)

			if err := handler.Process(t.Context(), &kgo.Record{Value: encodeCommand(t, command)}); err != nil {
				t.Fatalf("process: %v", err)
			}
		})
	}
}

func TestHandlerAcceptsZeroCoordinatesAndPrice(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	creator := NewMockcreateCommandUseCase(ctrl)
	dlq := NewMockdlqWriter(ctrl)
	metrics := NewMockmetrics(ctrl)
	creator.EXPECT().Execute(gomock.Any(), gomock.Any(), gomock.Cond(func(request model.CreateTripRequest) bool {
		zero := model.Coordinates{}
		return request.Price == 0 && request.StartPoint == zero && request.EndPoint == zero
	})).Return(model.Trip{}, createcommand.ResultCreated, nil)
	metrics.EXPECT().CommandConsumed(gomock.Any(), "ok")
	handler := newTestHandler(creator, dlq, metrics)
	command := validCommand()
	command["start_point"] = map[string]any{latitudeField: 0.0, longitudeField: 0.0}
	command["end_point"] = map[string]any{latitudeField: 0.0, longitudeField: 0.0}
	command[priceField] = 0

	if err := handler.Process(t.Context(), &kgo.Record{Value: encodeCommand(t, command)}); err != nil {
		t.Fatalf("process: %v", err)
	}
}

func TestConsumerSendsInvalidMessageToDLQAndProcessesNext(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	client := NewMockconsumerClient(ctrl)
	creator := NewMockcreateCommandUseCase(ctrl)
	dlq := NewMockdlqWriter(ctrl)
	metrics := NewMockmetrics(ctrl)
	handler := newTestHandler(creator, dlq, metrics)
	consumer := newTestConsumer(client, handler, metrics)
	invalid := &kgo.Record{
		Topic: testCommandsTopic, Partition: 2, Offset: 17,
		Key: []byte("driver"), Value: []byte("{"),
		Headers: []kgo.RecordHeader{{Key: "content-type", Value: []byte("application/json")}},
	}
	next := &kgo.Record{
		Topic: invalid.Topic, Partition: invalid.Partition, Offset: invalid.Offset + 1,
		Value: validCommandJSON(t),
	}
	partition := kgo.FetchTopicPartition{
		Topic: invalid.Topic,
		FetchPartition: kgo.FetchPartition{
			Partition:     invalid.Partition,
			HighWatermark: next.Offset + 1,
			Records:       []*kgo.Record{invalid, next},
		},
	}
	var dlqMessage *kgo.Record
	gomock.InOrder(
		dlq.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, message *kgo.Record) error {
				dlqMessage = message
				return nil
			},
		),
		client.EXPECT().CommitRecords(gomock.Any(), invalid).Return(nil),
		creator.EXPECT().Execute(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(model.Trip{}, createcommand.ResultCreated, nil),
		client.EXPECT().CommitRecords(gomock.Any(), next).Return(nil),
	)
	metrics.EXPECT().PublishFinished(gomock.Any(), testDLQTopic, gomock.Any())
	metrics.EXPECT().CommandConsumed(gomock.Any(), "dlq")
	metrics.EXPECT().CommandConsumed(gomock.Any(), "ok")
	metrics.EXPECT().SetConsumerLag(gomock.Any()).AnyTimes()

	if failed := consumer.processPartition(t.Context(), t.Context(), partition); failed != nil {
		t.Fatalf("partition stopped at offset %d", failed.Offset)
	}
	if dlqMessage == nil || dlqMessage.Topic != testDLQTopic ||
		string(dlqMessage.Key) != "driver" ||
		string(dlqMessage.Value) != "{" {
		t.Fatalf("unexpected DLQ message: %+v", dlqMessage)
	}
	headers := make(map[string]string, len(dlqMessage.Headers))
	for _, header := range dlqMessage.Headers {
		headers[header.Key] = string(header.Value)
	}
	if headers["content-type"] != "application/json" ||
		headers["dlq.reason"] != "decode_error" ||
		headers["dlq.error"] == "" ||
		headers["dlq.original_topic"] != testCommandsTopic ||
		headers["dlq.original_partition"] != "2" ||
		headers["dlq.original_offset"] != "17" ||
		headers["dlq.occurred_at"] == "" {
		t.Fatalf("unexpected DLQ headers: %+v", headers)
	}
}

func newTestHandler(creator createCommandUseCase, dlq dlqWriter, metrics metrics) *Handler {
	return NewHandler(
		creator,
		dlq,
		testDLQTopic,
		metrics,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		noop.NewTracerProvider(),
	)
}

func validCommandJSON(t *testing.T) []byte {
	t.Helper()
	return encodeCommand(t, validCommand())
}

func validCommand() map[string]any {
	return map[string]any{
		"command_id":   uuid.New(),
		"user_id":      uuid.New(),
		"driver_id":    uuid.New(),
		"start_point":  map[string]any{latitudeField: 59.9398, longitudeField: 30.3146},
		"end_point":    map[string]any{latitudeField: 59.9290, longitudeField: 30.3626},
		priceField:     1450,
		"issued_at":    "2026-08-24T12:00:00Z",
		"future_field": "ignored",
	}
}

func encodeCommand(t *testing.T, command map[string]any) []byte {
	t.Helper()
	value, err := json.Marshal(command)
	if err != nil {
		t.Fatalf("encode command: %v", err)
	}
	return value
}
