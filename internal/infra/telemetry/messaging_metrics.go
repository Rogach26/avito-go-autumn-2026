package telemetry

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type MessagingMetrics struct {
	publishDuration  metric.Float64Histogram
	eventsPublished  metric.Int64Counter
	commandsConsumed metric.Int64Counter
	consumerLag      atomic.Int64
}

func NewMessagingMetrics(meter metric.Meter) (*MessagingMetrics, error) {
	publishDuration, err := meter.Float64Histogram("messaging.publish.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create messaging publish duration histogram: %w", err)
	}
	eventsPublished, err := meter.Int64Counter("tripgo.events.published", metric.WithUnit("{event}"))
	if err != nil {
		return nil, fmt.Errorf("create events published counter: %w", err)
	}
	commandsConsumed, err := meter.Int64Counter("tripgo.commands.consumed", metric.WithUnit("{command}"))
	if err != nil {
		return nil, fmt.Errorf("create commands consumed counter: %w", err)
	}
	consumerLag, err := meter.Int64ObservableGauge("tripgo.consumer.lag", metric.WithUnit("{message}"))
	if err != nil {
		return nil, fmt.Errorf("create consumer lag gauge: %w", err)
	}

	metrics := &MessagingMetrics{
		publishDuration:  publishDuration,
		eventsPublished:  eventsPublished,
		commandsConsumed: commandsConsumed,
	}
	if _, err := meter.RegisterCallback(func(ctx context.Context, observer metric.Observer) error {
		observer.ObserveInt64(consumerLag, metrics.consumerLag.Load())
		return nil
	}, consumerLag); err != nil {
		return nil, fmt.Errorf("register consumer lag gauge: %w", err)
	}

	return metrics, nil
}

func (m *MessagingMetrics) PublishFinished(ctx context.Context, destination string, duration time.Duration) {
	m.publishDuration.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("messaging.destination.name", destination),
	))
}

func (m *MessagingMetrics) EventPublished(ctx context.Context, eventType, result string) {
	m.eventsPublished.Add(ctx, 1, metric.WithAttributes(
		attribute.String("event_type", eventType),
		attribute.String("result", result),
	))
}

func (m *MessagingMetrics) CommandConsumed(ctx context.Context, result string) {
	m.commandsConsumed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

func (m *MessagingMetrics) SetConsumerLag(lag int64) {
	m.consumerLag.Store(lag)
}
