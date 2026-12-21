package telemetry

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type ResilienceMetrics struct {
	attempts  metric.Int64Counter
	decisions metric.Int64Counter
}

func NewResilienceMetrics(meter metric.Meter) (*ResilienceMetrics, error) {
	attempts, err := meter.Int64Counter("tripgo.retry.attempts", metric.WithUnit("{attempt}"))
	if err != nil {
		return nil, fmt.Errorf("create retry attempts counter: %w", err)
	}
	decisions, err := meter.Int64Counter("tripgo.ratelimit.decisions", metric.WithUnit("{decision}"))
	if err != nil {
		return nil, fmt.Errorf("create rate limit decisions counter: %w", err)
	}
	return &ResilienceMetrics{attempts: attempts, decisions: decisions}, nil
}

func (m *ResilienceMetrics) RetryAttempt(ctx context.Context, operation, outcome string) {
	m.attempts.Add(ctx, 1, metric.WithAttributes(
		attribute.String("operation", operation),
		attribute.String("outcome", outcome),
	))
}

func (m *ResilienceMetrics) RateLimitDecision(ctx context.Context, operation, result string) {
	m.decisions.Add(ctx, 1, metric.WithAttributes(
		attribute.String("operation", operation),
		attribute.String("result", result),
	))
}
