package push

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pushv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/push/v1"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/ratelimit"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/retry"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/telemetry"
)

func testClient(t *testing.T, service pushv1.PushServiceClient) *Client {
	t.Helper()
	metrics, err := telemetry.NewResilienceMetrics(noop.Meter{})
	if err != nil {
		t.Fatal(err)
	}
	policy := retry.Policy{MaxAttempts: 3, Initial: 100 * time.Millisecond, Max: time.Second, Multiplier: 2}
	return &Client{
		client:  service,
		timeout: 3 * time.Second,
		retry:   retry.New(policy, slog.New(slog.DiscardHandler), metrics),
		limiter: ratelimit.New(1, 3),
		metrics: metrics,
	}
}

func TestClientRequestPosition(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	service := NewMockPushServiceClient(ctrl)
	var request *pushv1.SendPushRequest
	service.EXPECT().SendPush(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, received *pushv1.SendPushRequest, _ ...grpc.CallOption) (*pushv1.SendPushResponse, error) {
			request = received
			return &pushv1.SendPushResponse{}, nil
		},
	)
	client := testClient(t, service)
	driverID := uuid.New()
	tripID := uuid.New()

	if err := client.RequestPosition(t.Context(), driverID, tripID); err != nil {
		t.Fatalf("request position: %v", err)
	}
	if request.GetRequestId() == "" ||
		request.GetRecipientId() != driverID.String() ||
		request.GetKind() != pushv1.PushKind_PUSH_KIND_REQUEST_POSITION ||
		request.GetData()["trip_id"] != tripID.String() {
		t.Fatalf("unexpected request: %+v", request)
	}
}

func TestClientRequestPositionStatus(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	service := NewMockPushServiceClient(ctrl)
	service.EXPECT().SendPush(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, status.Error(codes.InvalidArgument, "invalid trip"))
	client := testClient(t, service)

	err := client.RequestPosition(t.Context(), uuid.New(), uuid.New())
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("status code = %s, want %s", status.Code(err), codes.InvalidArgument)
	}
}

func TestClientRequestPositionTimeout(t *testing.T) {
	for _, test := range []struct {
		latency time.Duration
		elapsed time.Duration
		code    codes.Code
	}{
		{800 * time.Millisecond, 800 * time.Millisecond, codes.OK},
		{2 * time.Second, time.Second, codes.DeadlineExceeded},
	} {
		t.Run(test.latency.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				service := NewMockPushServiceClient(gomock.NewController(t))
				service.EXPECT().SendPush(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
					func(ctx context.Context, _ *pushv1.SendPushRequest, _ ...grpc.CallOption) (*pushv1.SendPushResponse, error) {
						select {
						case <-time.After(test.latency):
							return &pushv1.SendPushResponse{}, nil
						case <-ctx.Done():
							return nil, status.FromContextError(ctx.Err()).Err()
						}
					},
				)
				client := testClient(t, service)
				client.timeout = time.Second
				start := time.Now()
				err := client.RequestPosition(t.Context(), uuid.New(), uuid.New())
				if status.Code(err) != test.code || time.Since(start) != test.elapsed {
					t.Fatalf("request duration %s, error %v", time.Since(start), err)
				}
			})
		})
	}
}

func TestRetryAfterAndRequestID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service := NewMockPushServiceClient(gomock.NewController(t))
		var id string
		service.EXPECT().SendPush(gomock.Any(), gomock.Any(), gomock.Any()).Times(2).DoAndReturn(
			func(_ context.Context, r *pushv1.SendPushRequest, opts ...grpc.CallOption) (*pushv1.SendPushResponse, error) {
				if id == "" {
					id = r.RequestId
					for _, opt := range opts {
						if header, ok := opt.(grpc.HeaderCallOption); ok {
							*header.HeaderAddr = metadata.Pairs("retry-after", "1")
						}
					}
					return nil, status.Error(codes.ResourceExhausted, "throttled")
				}
				if r.RequestId != id {
					t.Fatal("retry changed request_id")
				}
				return &pushv1.SendPushResponse{}, nil
			},
		)
		client := testClient(t, service)
		start := time.Now()
		err := client.RequestPosition(t.Context(), uuid.New(), uuid.New())
		if err != nil || time.Since(start) != time.Second {
			t.Fatalf("request duration %s, error %v", time.Since(start), err)
		}
	})
}

func TestRetryAlsoRequiresToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service := NewMockPushServiceClient(gomock.NewController(t))
		service.EXPECT().SendPush(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(nil, status.Error(codes.Unavailable, "unavailable"))
		client := testClient(t, service)
		client.limiter = ratelimit.New(1, 1)
		start := time.Now()
		err := client.RequestPosition(t.Context(), uuid.New(), uuid.New())
		if !errors.Is(err, errRateLimitExceeded) || time.Since(start) != 100*time.Millisecond {
			t.Fatalf("request duration %s, error %v", time.Since(start), err)
		}
	})
}
