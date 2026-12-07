//go:build integration

package tripcommands_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/Rogach26/avito-go-autumn-2026/internal/consumer/tripcommands"
	infraKafka "github.com/Rogach26/avito-go-autumn-2026/internal/infra/kafka"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/postgres/transaction"
	processedcommand "github.com/Rogach26/avito-go-autumn-2026/internal/repository/processedcommand"
	triprepository "github.com/Rogach26/avito-go-autumn-2026/internal/repository/trip"
	createusecase "github.com/Rogach26/avito-go-autumn-2026/internal/usecase/trip/create"
	"github.com/Rogach26/avito-go-autumn-2026/internal/usecase/trip/createcommand"
)

const integrationTimeout = 10 * time.Second

type integrationMetrics struct{}

func (integrationMetrics) Created(context.Context)                 {}
func (integrationMetrics) CommandConsumed(context.Context, string) {}
func (integrationMetrics) PublishFinished(context.Context, string, time.Duration) {
}
func (integrationMetrics) SetConsumerLag(int64) {}

func TestConsumerCreatesTripFromKafka(t *testing.T) {
	databaseURL := requiredEnvironment(t, "DATABASE_URL")
	brokers := splitBrokers(requiredEnvironment(t, "BROKER_BROKERS"))
	topic, dlqTopic := createIntegrationTopics(t, brokers)

	poolContext, poolCancel := context.WithTimeout(t.Context(), integrationTimeout)
	pool, err := pgxpool.New(poolContext, databaseURL)
	poolCancel()
	if err != nil {
		t.Fatalf("create database pool: %v", err)
	}
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	metrics := integrationMetrics{}
	tripRepository := triprepository.NewRepository(pool, 3*time.Second)
	txManager := transaction.NewManager(pool, 3*time.Second, logger)
	createTrip := createusecase.New(tripRepository, txManager, metrics, logger)
	commandRepository := processedcommand.NewRepository(pool, 3*time.Second)
	createCommand := createcommand.New(commandRepository, createTrip, txManager)

	commandID := uuid.New()
	userID := uuid.New()
	driverID := uuid.New()
	t.Cleanup(func() {
		cleanupContext, cancel := context.WithTimeout(context.Background(), integrationTimeout)
		defer cancel()
		if _, cleanupErr := pool.Exec(cleanupContext, "DELETE FROM trips WHERE driver_id = $1", driverID); cleanupErr != nil {
			t.Errorf("cleanup trip: %v", cleanupErr)
		}
	})

	lag := tripcommands.NewConsumerLag(metrics.SetConsumerLag)
	consumerClient, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(topic),
		kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.OnPartitionsRevoked(lag.RemovePartitions),
		kgo.OnPartitionsLost(lag.RemovePartitions),
	)
	if err != nil {
		t.Fatalf("create Kafka consumer: %v", err)
	}

	producer, err := infraKafka.NewProducer(brokers, integrationTimeout)
	if err != nil {
		consumerClient.Close()
		t.Fatalf("create Kafka producer: %v", err)
	}
	t.Cleanup(func() {
		closeContext, cancel := context.WithTimeout(context.Background(), integrationTimeout)
		defer cancel()
		if closeErr := producer.Close(closeContext); closeErr != nil {
			t.Errorf("close Kafka producer: %v", closeErr)
		}
	})

	handler := tripcommands.NewHandler(
		createCommand,
		producer,
		dlqTopic,
		metrics,
		logger,
		noop.NewTracerProvider(),
	)
	consumer := tripcommands.NewConsumer(
		consumerClient,
		handler,
		lag,
		logger,
		noop.NewTracerProvider(),
		integrationTimeout,
	)
	consumer.Start(t.Context())
	t.Cleanup(func() {
		shutdownContext, cancel := context.WithTimeout(context.Background(), integrationTimeout)
		defer cancel()
		if shutdownErr := consumer.Shutdown(shutdownContext); shutdownErr != nil {
			t.Errorf("shutdown consumer: %v", shutdownErr)
		}
	})

	command, err := json.Marshal(map[string]any{
		"command_id": commandID,
		"user_id":    userID,
		"driver_id":  driverID,
		"start_point": map[string]float64{
			"latitude":  59.9398,
			"longitude": 30.3146,
		},
		"end_point": map[string]float64{
			"latitude":  59.929,
			"longitude": 30.3626,
		},
		"price":     1450,
		"issued_at": time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("encode command: %v", err)
	}
	if err := producer.Write(t.Context(), &kgo.Record{
		Topic: topic,
		Key:   []byte(driverID.String()),
		Value: command,
		Headers: []kgo.RecordHeader{
			{Key: "content-type", Value: []byte("application/json")},
		},
	}); err != nil {
		t.Fatalf("publish command: %v", err)
	}

	tripID := waitForProcessedCommand(t, pool, commandID)
	trip, err := tripRepository.Get(t.Context(), tripID)
	if err != nil {
		t.Fatalf("get created trip: %v", err)
	}
	if trip.UserID != userID || trip.DriverID != driverID || trip.Price != 1450 {
		t.Fatalf("unexpected created trip: %+v", trip)
	}
}

func createIntegrationTopics(t *testing.T, brokers []string) (string, string) {
	t.Helper()
	client, err := kgo.NewClient(kgo.SeedBrokers(brokers...))
	if err != nil {
		t.Fatalf("create Kafka admin client: %v", err)
	}
	t.Cleanup(client.Close)

	topic := "trip-service-integration-" + uuid.NewString()
	dlqTopic := topic + ".dlq"
	t.Cleanup(func() {
		cleanupContext, cancel := context.WithTimeout(context.Background(), integrationTimeout)
		defer cancel()
		request := kmsg.NewPtrDeleteTopicsRequest()
		request.TopicNames = []string{topic, dlqTopic}
		request.Topics = []kmsg.DeleteTopicsRequestTopic{{Topic: &topic}, {Topic: &dlqTopic}}
		response, err := request.RequestWith(cleanupContext, client)
		if err != nil {
			t.Errorf("delete integration topics: %v", err)
			return
		}
		for _, result := range response.Topics {
			if err := kerr.ErrorForCode(result.ErrorCode); err != nil && !errors.Is(err, kerr.UnknownTopicOrPartition) {
				t.Errorf("delete integration topic: %v", err)
			}
		}
	})

	ctx, cancel := context.WithTimeout(t.Context(), integrationTimeout)
	defer cancel()
	request := kmsg.NewPtrCreateTopicsRequest()
	request.Topics = []kmsg.CreateTopicsRequestTopic{
		{Topic: topic, NumPartitions: 1, ReplicationFactor: 1},
		{Topic: dlqTopic, NumPartitions: 1, ReplicationFactor: 1},
	}
	response, err := request.RequestWith(ctx, client)
	if err != nil {
		t.Fatalf("create integration topics: %v", err)
	}
	for _, result := range response.Topics {
		if err := kerr.ErrorForCode(result.ErrorCode); err != nil {
			t.Fatalf("create integration topic %s: %v", result.Topic, err)
		}
	}
	return topic, dlqTopic
}

func waitForProcessedCommand(t *testing.T, pool *pgxpool.Pool, commandID uuid.UUID) uuid.UUID {
	t.Helper()
	deadline := time.NewTimer(integrationTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		var tripID uuid.UUID
		err := pool.QueryRow(
			t.Context(),
			"SELECT trip_id FROM processed_commands WHERE command_id = $1",
			commandID,
		).Scan(&tripID)
		if err == nil {
			return tripID
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("find processed command: %v", err)
		}

		select {
		case <-deadline.C:
			t.Fatal("command was not processed")
		case <-ticker.C:
		}
	}
}

func requiredEnvironment(t *testing.T, name string) string {
	t.Helper()
	value := os.Getenv(name)
	if value == "" {
		t.Fatalf("%s is required", name)
	}
	return value
}

func splitBrokers(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' })
}
