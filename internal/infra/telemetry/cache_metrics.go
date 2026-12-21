package telemetry

import (
	"context"
	"fmt"
	"sync/atomic"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type CacheMetrics struct {
	requests  metric.Int64Counter
	evictions metric.Int64Counter
	size      atomic.Int64
}

func NewCacheMetrics(meter metric.Meter) (*CacheMetrics, error) {
	requests, err := meter.Int64Counter("tripgo.cache.requests", metric.WithUnit("{request}"))
	if err != nil {
		return nil, fmt.Errorf("create cache requests counter: %w", err)
	}
	evictions, err := meter.Int64Counter("tripgo.cache.evictions", metric.WithUnit("{entry}"))
	if err != nil {
		return nil, fmt.Errorf("create cache evictions counter: %w", err)
	}
	size, err := meter.Int64ObservableGauge("tripgo.cache.size", metric.WithUnit("{entry}"))
	if err != nil {
		return nil, fmt.Errorf("create cache size gauge: %w", err)
	}
	metrics := &CacheMetrics{requests: requests, evictions: evictions}
	if _, err := meter.RegisterCallback(func(_ context.Context, observer metric.Observer) error {
		observer.ObserveInt64(size, metrics.size.Load())
		return nil
	}, size); err != nil {
		return nil, fmt.Errorf("register cache size gauge: %w", err)
	}
	return metrics, nil
}

func (m *CacheMetrics) CacheRequest(ctx context.Context, result string) {
	m.requests.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

func (m *CacheMetrics) CacheSizeChanged(delta int64) {
	m.size.Add(delta)
}

func (m *CacheMetrics) CacheEvicted(ctx context.Context, reason string) {
	m.evictions.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
}
