package push

import "context"

type rateLimitMetrics interface {
	RateLimitDecision(ctx context.Context, operation, result string)
}
