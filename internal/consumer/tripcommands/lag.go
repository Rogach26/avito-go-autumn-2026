package tripcommands

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

const consumerLagInterval = 5 * time.Second

type ConsumerLag struct {
	client         *kadm.Client
	group          string
	topic          string
	requestTimeout time.Duration
	record         func(int64)
	logger         *slog.Logger
}

func NewConsumerLag(
	client *kgo.Client,
	group string,
	topic string,
	requestTimeout time.Duration,
	record func(int64),
	logger *slog.Logger,
) *ConsumerLag {
	return &ConsumerLag{
		client:         kadm.NewClient(client),
		group:          group,
		topic:          topic,
		requestTimeout: requestTimeout,
		record:         record,
		logger:         logger,
	}
}

func (l *ConsumerLag) Run(ctx context.Context) {
	ticker := time.NewTicker(consumerLagInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		lag, err := l.read(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			l.logger.WarnContext(ctx, "read Kafka consumer lag", "group", l.group, "topic", l.topic, "error", err)
			continue
		}
		l.record(lag)
	}
}

func (l *ConsumerLag) read(ctx context.Context) (int64, error) {
	requestContext, cancel := context.WithTimeout(ctx, l.requestTimeout)
	defer cancel()

	lags, err := l.client.Lag(requestContext, l.group)
	if err != nil {
		return 0, err
	}
	groupLag, ok := lags[l.group]
	if !ok {
		return 0, fmt.Errorf("group %q missing from lag response", l.group)
	}
	if err := groupLag.Error(); err != nil {
		return 0, err
	}
	partitions := groupLag.Lag[l.topic]
	if len(partitions) == 0 {
		return 0, fmt.Errorf("topic %q missing from lag response", l.topic)
	}

	var total int64
	for partition, lag := range partitions {
		if lag.Err != nil {
			return 0, fmt.Errorf("partition %d: %w", partition, lag.Err)
		}
		total += lag.Lag
	}
	return total, nil
}
