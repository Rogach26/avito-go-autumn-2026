package push

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pushv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/push/v1"
	grpcmiddleware "github.com/Rogach26/avito-go-autumn-2026/internal/grpc/middleware"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/ratelimit"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/retry"
)

//go:generate go tool mockgen -destination mocks_test.go -package ${GOPACKAGE} github.com/Rogach26/avito-go-autumn-2026/internal/generated/push/v1 PushServiceClient

const pushOperation = "push"

var errRateLimitExceeded = errors.New("push rate limit exceeded")

type Client struct {
	connection *grpc.ClientConn
	client     pushv1.PushServiceClient
	timeout    time.Duration
	retry      *retry.Retry
	limiter    *ratelimit.Limiter
	metrics    rateLimitMetrics
}

func New(
	address string,
	timeout time.Duration,
	tracerProvider trace.TracerProvider,
	metrics grpcmiddleware.RPCMetrics,
	retrier *retry.Retry,
	limiter *ratelimit.Limiter,
	decisions rateLimitMetrics,
) (*Client, error) {
	connection, err := grpc.NewClient(
		address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(
			grpcmiddleware.ClientTracing(tracerProvider),
			grpcmiddleware.ClientMetrics(metrics),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("create Push Service connection: %w", err)
	}
	return &Client{
		connection: connection,
		client:     pushv1.NewPushServiceClient(connection),
		timeout:    timeout,
		retry:      retrier,
		limiter:    limiter,
		metrics:    decisions,
	}, nil
}

func (c *Client) RequestPosition(ctx context.Context, driverID, tripID uuid.UUID) error {
	requestContext, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	request := &pushv1.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: driverID.String(),
		Kind:        pushv1.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data:        map[string]string{"trip_id": tripID.String()},
	}
	var header, trailer metadata.MD
	err := c.retry.Do(requestContext, pushOperation, func(attemptContext context.Context) error {
		if !c.limiter.Allow() {
			c.metrics.RateLimitDecision(attemptContext, pushOperation, "throttled")
			return errRateLimitExceeded
		}
		c.metrics.RateLimitDecision(attemptContext, pushOperation, "allowed")
		header, trailer = nil, nil
		_, err := c.client.SendPush(attemptContext, request, grpc.Header(&header), grpc.Trailer(&trailer))
		return err
	}, func(err error) (time.Duration, bool) {
		return classifyPushError(err, header, trailer)
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			err = status.FromContextError(err).Err()
		}
		return fmt.Errorf("send position push: %w", err)
	}
	return nil
}

func classifyPushError(err error, header, trailer metadata.MD) (time.Duration, bool) {
	switch status.Code(err) {
	case codes.ResourceExhausted:
		return retryAfter(header, trailer), true
	case codes.Unavailable, codes.DeadlineExceeded:
		return retry.NoRetryAfter, true
	default:
		return retry.NoRetryAfter, errors.Is(err, context.DeadlineExceeded)
	}
}

func retryAfter(sources ...metadata.MD) time.Duration {
	for _, source := range sources {
		for _, raw := range source.Get("retry-after") {
			value := strings.TrimSpace(raw)
			if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
				return time.Duration(seconds) * time.Second
			}
			if date, err := http.ParseTime(value); err == nil {
				return max(0, time.Until(date))
			}
		}
	}
	return retry.NoRetryAfter
}

func (c *Client) Close() error {
	return c.connection.Close()
}
