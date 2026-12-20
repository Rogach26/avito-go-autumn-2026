package middleware

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
)

type RPCMetrics interface {
	ServerFinished(ctx context.Context, method string, code codes.Code, duration time.Duration)
	ClientFinished(ctx context.Context, method string, code codes.Code, duration time.Duration)
}
