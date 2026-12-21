package kafka

import (
	"context"
	"errors"
	"fmt"
	"net"
	"syscall"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/retry"
)

type Producer struct {
	client         *kgo.Client
	requestTimeout time.Duration
	retry          *retry.Retry
}

func NewProducer(brokers []string, requestTimeout time.Duration, retrier *retry.Retry) (*Producer, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.AllowIdempotentProduceCancellation(),
		kgo.RecordRetries(0),
	)
	if err != nil {
		return nil, fmt.Errorf("create Kafka producer: %w", err)
	}
	return &Producer{client: client, requestTimeout: requestTimeout, retry: retrier}, nil
}

func NewConsumerClient(
	brokers []string,
	group string,
	topic string,
) (*kgo.Client, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topic),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
	)
	if err != nil {
		return nil, fmt.Errorf("create Kafka consumer: %w", err)
	}
	return client, nil
}

func (p *Producer) Write(ctx context.Context, record *kgo.Record) error {
	publishContext, cancel := context.WithTimeout(ctx, p.requestTimeout)
	defer cancel()

	err := p.retry.Do(publishContext, "kafka.publish", func(attemptContext context.Context) error {
		attempt := *record
		done := make(chan error, 1)
		p.client.Produce(attemptContext, &attempt, func(_ *kgo.Record, err error) {
			done <- err
		})
		select {
		case err := <-done:
			return err
		case <-attemptContext.Done():
			return attemptContext.Err()
		}
	}, classifyPublishError)
	if err != nil {
		return fmt.Errorf("produce Kafka message: %w", err)
	}
	return nil
}

func classifyPublishError(err error) (time.Duration, bool) {
	var networkError net.Error
	return retry.NoRetryAfter, kerr.IsRetriable(err) ||
		kgo.IsRetryableBrokerErr(err) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, kgo.ErrRecordTimeout) ||
		errors.Is(err, kgo.ErrRecordRetries) ||
		errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.As(err, &networkError) && networkError.Timeout()
}

func (p *Producer) Close(ctx context.Context) error {
	flushError := p.client.Flush(ctx)
	clientClosed := make(chan struct{})
	go func() {
		p.client.Close()
		close(clientClosed)
	}()
	select {
	case <-clientClosed:
	case <-ctx.Done():
	}
	if flushError != nil {
		return fmt.Errorf("flush Kafka producer: %w", flushError)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("close Kafka producer: %w", err)
	}
	return nil
}
