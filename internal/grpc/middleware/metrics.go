package middleware

import (
	"context"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
)

func Metrics(metrics RPCMetrics) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		request any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		startedAt := time.Now()
		response, err := handler(ctx, request)
		metrics.ServerFinished(ctx, info.FullMethod, status.Code(err), time.Since(startedAt))
		return response, err
	}
}

func ClientMetrics(metrics RPCMetrics) grpc.UnaryClientInterceptor {
	return func(
		ctx context.Context,
		method string,
		request any,
		reply any,
		connection *grpc.ClientConn,
		invoker grpc.UnaryInvoker,
		options ...grpc.CallOption,
	) error {
		startedAt := time.Now()
		err := invoker(ctx, method, request, reply, connection, options...)
		metrics.ClientFinished(ctx, method, status.Code(err), time.Since(startedAt))
		return err
	}
}
