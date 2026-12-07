package grpcserver

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	tripv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/trip/v1"
)

type blockingTripService struct {
	tripv1.UnimplementedTripServiceServer
	entered chan struct{}
	release chan struct{}
}

func (s *blockingTripService) GetTrip(context.Context, *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	close(s.entered)
	<-s.release
	return &tripv1.Trip{}, nil
}

func TestGracefulStopReturnsOnDeadlineWhileRPCIsRunning(t *testing.T) {
	t.Parallel()
	service := &blockingTripService{entered: make(chan struct{}), release: make(chan struct{})}
	listener := bufconn.Listen(1 << 20)
	server := &Server{listener: listener, server: grpc.NewServer()}
	tripv1.RegisterTripServiceServer(server.server, service)
	serveResult := make(chan error, 1)
	go func() { serveResult <- server.Run() }()
	t.Cleanup(func() {
		close(service.release)
		server.server.Stop()
		if err := <-serveResult; err != nil {
			t.Errorf("serve gRPC: %v", err)
		}
	})

	connection, err := grpc.NewClient(
		"passthrough:///test",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
	)
	if err != nil {
		t.Fatalf("create gRPC client: %v", err)
	}
	t.Cleanup(func() { _ = connection.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	rpcResult := make(chan error, 1)
	go func() {
		_, err := tripv1.NewTripServiceClient(connection).GetTrip(ctx, &tripv1.GetTripRequest{})
		rpcResult <- err
	}()
	select {
	case <-service.entered:
	case <-ctx.Done():
		t.Fatal("RPC did not start")
	}

	shutdownContext, cancelShutdown := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancelShutdown()
	shutdownResult := make(chan error, 1)
	go func() { shutdownResult <- server.GracefulStop(shutdownContext) }()
	select {
	case err := <-shutdownResult:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected shutdown deadline error, got %v", err)
		}
	case <-ctx.Done():
		t.Fatal("shutdown waited for the handler after its deadline")
	}
	select {
	case err := <-rpcResult:
		if status.Code(err) != codes.Unavailable {
			t.Fatalf("expected force stop to close the RPC, got %v", err)
		}
	case <-ctx.Done():
		t.Fatal("force stop did not close the RPC")
	}
}
