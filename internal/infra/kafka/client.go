package kafka

import (
	"context"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

type Producer struct {
	client         *kgo.Client
	requestTimeout time.Duration
}

func NewProducer(brokers []string, requestTimeout time.Duration) (*Producer, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.AllowIdempotentProduceCancellation(),
	)
	if err != nil {
		return nil, fmt.Errorf("create Kafka producer: %w", err)
	}
	return &Producer{client: client, requestTimeout: requestTimeout}, nil
}

func NewConsumerClient(
	brokers []string,
	group string,
	topic string,
	onPartitionsRemoved func(context.Context, *kgo.Client, map[string][]int32),
) (*kgo.Client, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topic),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.OnPartitionsRevoked(onPartitionsRemoved),
		kgo.OnPartitionsLost(onPartitionsRemoved),
	)
	if err != nil {
		return nil, fmt.Errorf("create Kafka consumer: %w", err)
	}
	return client, nil
}

func (p *Producer) Write(ctx context.Context, record *kgo.Record) error {
	publishContext, cancel := context.WithTimeout(ctx, p.requestTimeout)
	defer cancel()

	if err := p.client.ProduceSync(publishContext, record).FirstErr(); err != nil {
		return fmt.Errorf("produce Kafka message: %w", err)
	}
	return nil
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
