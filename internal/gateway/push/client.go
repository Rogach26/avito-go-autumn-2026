package push

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	pushv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/push/v1"
	grpcmiddleware "github.com/Rogach26/avito-go-autumn-2026/internal/grpc/middleware"
)

//go:generate go tool mockgen -destination mocks_test.go -package ${GOPACKAGE} github.com/Rogach26/avito-go-autumn-2026/internal/generated/push/v1 PushServiceClient

type Client struct {
	connection *grpc.ClientConn
	client     pushv1.PushServiceClient
	timeout    time.Duration
}

func New(
	address string,
	timeout time.Duration,
	tracerProvider trace.TracerProvider,
	metrics grpcmiddleware.RPCMetrics,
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
	}, nil
}

func (c *Client) RequestPosition(ctx context.Context, driverID, tripID uuid.UUID) error {
	requestContext, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	_, err := c.client.SendPush(requestContext, &pushv1.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: driverID.String(),
		Kind:        pushv1.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data:        map[string]string{"trip_id": tripID.String()},
	})
	if err != nil {
		return fmt.Errorf("send position push: %w", err)
	}
	return nil
}

func (c *Client) Close() error {
	return c.connection.Close()
}
