package telemetry

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/grpc/codes"
)

type RPCMetrics struct {
	serverDuration metric.Float64Histogram
	clientDuration metric.Float64Histogram
}

func NewRPCMetrics(meter metric.Meter) (*RPCMetrics, error) {
	serverDuration, err := meter.Float64Histogram("rpc.server.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create RPC server duration histogram: %w", err)
	}
	clientDuration, err := meter.Float64Histogram("rpc.client.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create RPC client duration histogram: %w", err)
	}

	return &RPCMetrics{serverDuration: serverDuration, clientDuration: clientDuration}, nil
}

func (m *RPCMetrics) ServerFinished(ctx context.Context, method string, code codes.Code, duration time.Duration) {
	m.serverDuration.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("rpc.method", method),
		attribute.Int("rpc.grpc.status_code", int(code)),
	))
}

func (m *RPCMetrics) ClientFinished(ctx context.Context, method string, code codes.Code, duration time.Duration) {
	m.clientDuration.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("rpc.method", method),
		attribute.Int("rpc.grpc.status_code", int(code)),
	))
}
