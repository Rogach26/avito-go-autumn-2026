//go:build integration

package tripcommands_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/Rogach26/avito-go-autumn-2026/internal/consumer/tripcommands"
	infraKafka "github.com/Rogach26/avito-go-autumn-2026/internal/infra/kafka"
)

func TestConsumerLagIncludesBacklogOnOtherPartition(t *testing.T) {
	const totalRecords = 10

	brokers := splitBrokers(requiredEnvironment(t, "BROKER_BROKERS"))
	topic, _ := createIntegrationTopics(t, brokers, 2)
	ctx, cancel := context.WithTimeout(t.Context(), 3*integrationTimeout)
	defer cancel()

	producer, err := kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatalf("create Kafka producer: %v", err)
	}
	t.Cleanup(producer.Close)

	client, err := infraKafka.NewConsumerClient(brokers, topic, topic)
	if err != nil {
		t.Fatalf("create Kafka consumer: %v", err)
	}

	handlerEntered := make(chan struct{}, 1)
	processed := make(chan struct{}, totalRecords)
	barrier, release := context.WithCancel(context.Background())
	defer release()
	handler := lagIntegrationHandler(func(ctx context.Context, record *kgo.Record) error {
		if record.Partition == 0 {
			select {
			case handlerEntered <- struct{}{}:
			default:
			}
			select {
			case <-barrier.Done():
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		select {
		case processed <- struct{}{}:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	samples := make(chan int64, 16)
	lag := tripcommands.NewConsumerLag(client, topic, topic, integrationTimeout, func(value int64) {
		select {
		case samples <- value:
		case <-ctx.Done():
		}
	}, logger)
	consumer := tripcommands.NewConsumer(client, handler, lag.Run, logger, noop.NewTracerProvider(), integrationTimeout)
	consumer.Start(ctx)
	t.Cleanup(func() {
		shutdownContext, cancel := context.WithTimeout(context.Background(), integrationTimeout)
		defer cancel()
		if err := consumer.Shutdown(shutdownContext); err != nil {
			t.Errorf("shutdown consumer: %v", err)
		}
	})

	if err := producer.ProduceSync(ctx, &kgo.Record{Topic: topic, Partition: 0}).FirstErr(); err != nil {
		t.Fatalf("publish to partition 0: %v", err)
	}
	select {
	case <-handlerEntered:
	case <-ctx.Done():
		t.Fatalf("wait for partition 0 handler: %v", ctx.Err())
	}

	records := make([]*kgo.Record, totalRecords-1)
	for i := range records {
		records[i] = &kgo.Record{Topic: topic, Partition: 1}
	}
	if err := producer.ProduceSync(ctx, records...).FirstErr(); err != nil {
		t.Fatalf("publish backlog to partition 1: %v", err)
	}
	waitForConsumerLag(t, ctx, samples, totalRecords)
	release()

	for i := range totalRecords {
		select {
		case <-processed:
		case <-ctx.Done():
			t.Fatalf("processed %d of %d records: %v", i, totalRecords, ctx.Err())
		}
	}
	waitForConsumerLag(t, ctx, samples, 0)
}

type lagIntegrationHandler func(context.Context, *kgo.Record) error

func (handler lagIntegrationHandler) Process(ctx context.Context, record *kgo.Record) error {
	return handler(ctx, record)
}

func waitForConsumerLag(t *testing.T, ctx context.Context, samples <-chan int64, want int64) {
	t.Helper()
	last := int64(-1)
	for {
		select {
		case last = <-samples:
			if last == want {
				return
			}
		case <-ctx.Done():
			t.Fatalf("consumer lag = %d, want %d: %v", last, want, ctx.Err())
		}
	}
}
