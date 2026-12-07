package middleware

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func Recover(logger *slog.Logger) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		request any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (response any, err error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.ErrorContext(
					ctx,
					"panic recovered",
					"method", info.FullMethod,
					"error", fmt.Sprint(recovered),
					"stack", string(debug.Stack()),
				)
				response = nil
				err = status.Error(codes.Internal, "internal error")
			}
		}()
		return handler(ctx, request)
	}
}
