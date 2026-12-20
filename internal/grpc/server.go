package grpcserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"

	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	tripv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/trip/v1"
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/middleware"
)

type Server struct {
	listener net.Listener
	server   *grpc.Server
}

func NewServer(
	address string,
	tripService tripv1.TripServiceServer,
	logger *slog.Logger,
	tracerProvider trace.TracerProvider,
	metrics middleware.RPCMetrics,
) (*Server, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("listen gRPC: %w", err)
	}
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(
		middleware.Tracing(tracerProvider),
		middleware.Logging(logger),
		middleware.Metrics(metrics),
		middleware.Recover(logger),
	))
	tripv1.RegisterTripServiceServer(server, tripService)
	healthServer := health.NewServer()
	healthServer.SetServingStatus(tripv1.TripService_ServiceDesc.ServiceName, healthv1.HealthCheckResponse_SERVING)
	healthv1.RegisterHealthServer(server, healthServer)
	reflection.Register(server)
	return &Server{listener: listener, server: server}, nil
}

func (s *Server) Run() error {
	err := s.server.Serve(s.listener)
	if errors.Is(err, grpc.ErrServerStopped) {
		return nil
	}
	return err
}

func (s *Server) GracefulStop(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.server.GracefulStop()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		go s.server.Stop()
		return ctx.Err()
	}
}

func (s *Server) Address() string {
	return s.listener.Addr().String()
}
