package push

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pushv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/push/v1"
)

func TestClientRequestPosition(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	service := NewMockPushServiceClient(ctrl)
	var request *pushv1.SendPushRequest
	service.EXPECT().SendPush(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, received *pushv1.SendPushRequest, _ ...grpc.CallOption) (*pushv1.SendPushResponse, error) {
			request = received
			return &pushv1.SendPushResponse{}, nil
		},
	)
	client := &Client{client: service, timeout: time.Second}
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
	service.EXPECT().SendPush(gomock.Any(), gomock.Any()).
		Return(nil, status.Error(codes.Unavailable, "unavailable"))
	client := &Client{client: service, timeout: time.Second}

	err := client.RequestPosition(t.Context(), uuid.New(), uuid.New())
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("status code = %s, want %s", status.Code(err), codes.Unavailable)
	}
}

func TestClientRequestPositionTimeout(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	service := NewMockPushServiceClient(ctrl)
	service.EXPECT().SendPush(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _ *pushv1.SendPushRequest, _ ...grpc.CallOption) (*pushv1.SendPushResponse, error) {
			<-ctx.Done()
			return nil, status.FromContextError(ctx.Err()).Err()
		},
	)
	client := &Client{client: service, timeout: time.Millisecond}

	err := client.RequestPosition(t.Context(), uuid.New(), uuid.New())
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("status code = %s, want %s", status.Code(err), codes.DeadlineExceeded)
	}
}
