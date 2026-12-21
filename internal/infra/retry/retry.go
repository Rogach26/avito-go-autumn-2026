package retry

import (
	"context"
	"crypto/rand"
	"log/slog"
	"math"
	"time"
)

const NoRetryAfter time.Duration = -1

const (
	outcomeRetry     = "retry"
	outcomeSuccess   = "success"
	outcomeExhausted = "exhausted"
)

type Policy struct {
	MaxAttempts int
	Initial     time.Duration
	Max         time.Duration
	Multiplier  float64
	Jitter      float64
}

type Retry struct {
	policy  Policy
	logger  *slog.Logger
	metrics metrics
}

func New(policy Policy, logger *slog.Logger, metrics metrics) *Retry {
	return &Retry{policy: policy, logger: logger, metrics: metrics}
}

func (r *Retry) Do(
	ctx context.Context,
	operation string,
	attempt func(context.Context) error,
	classify func(error) (time.Duration, bool),
) error {
	for n := 1; ctx.Err() == nil; n++ {
		if n > 1 {
			r.metrics.RetryAttempt(ctx, operation, outcomeRetry)
		}
		err := attempt(ctx)
		if err == nil {
			r.metrics.RetryAttempt(ctx, operation, outcomeSuccess)
			return nil
		}
		if ctx.Err() != nil {
			break
		}
		delay, retryable := classify(err)
		if !retryable {
			return err
		}
		if n >= r.policy.MaxAttempts {
			r.metrics.RetryAttempt(ctx, operation, outcomeExhausted)
			return err
		}
		if delay == NoRetryAfter {
			var random [1]byte
			_, _ = rand.Read(random[:])
			delay = r.policy.backoff(n-1, float64(random[0])/math.MaxUint8)
		}
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
			r.metrics.RetryAttempt(ctx, operation, outcomeExhausted)
			return err
		}
		r.logger.WarnContext(ctx, "retry outgoing call", "operation", operation, "attempt", n+1, "delay", delay, "error", err)
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
	}
	if ctx.Err() == context.DeadlineExceeded {
		r.metrics.RetryAttempt(ctx, operation, outcomeExhausted)
	}
	return ctx.Err()
}

func (p Policy) backoff(index int, random float64) time.Duration {
	base := min(float64(p.Max), float64(p.Initial)*math.Pow(p.Multiplier, float64(index)))
	delay := base * (1 + p.Jitter*(2*random-1))
	if delay >= float64(p.Max) {
		return p.Max
	}
	return time.Duration(delay)
}
