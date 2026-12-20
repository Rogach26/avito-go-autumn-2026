package middleware

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func Logging(logger *slog.Logger) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		request any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		startedAt := time.Now()
		response, err := handler(ctx, request)

		code := status.Code(err)
		level := slog.LevelInfo
		attributes := []slog.Attr{
			slog.String("method", info.FullMethod),
			slog.String("status", code.String()),
			slog.Int64("duration_ms", time.Since(startedAt).Milliseconds()),
		}
		if code == codes.Internal {
			if cause := errors.Unwrap(err); cause != nil {
				level = slog.LevelError
				attributes = append(attributes, slog.Any("error", cause))
			}
		}
		logger.LogAttrs(ctx, level, "gRPC request handled", attributes...)
		return response, err
	}
}
