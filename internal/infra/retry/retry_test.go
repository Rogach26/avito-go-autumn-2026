package retry

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"go.uber.org/mock/gomock"
)

const testOperation = "push"

func TestBackoffJitterAndCap(t *testing.T) {
	policy := Policy{Initial: 100 * time.Millisecond, Max: time.Second, Multiplier: 2, Jitter: 0.2}
	for _, test := range []struct {
		index  int
		random float64
		want   time.Duration
	}{
		{0, 0, 80 * time.Millisecond},
		{0, 0.5, 100 * time.Millisecond},
		{0, 1, 120 * time.Millisecond},
		{1, 0.5, 200 * time.Millisecond},
		{2, 0.5, 400 * time.Millisecond},
		{4, 1, time.Second},
		{4, 0, 800 * time.Millisecond},
	} {
		if got := policy.backoff(test.index, test.random); got != test.want {
			t.Errorf("backoff(%d, %f) = %s, want %s", test.index, test.random, got, test.want)
		}
	}
}

func TestRetry(t *testing.T) {
	failure := errors.New("failed request")
	for _, test := range []struct {
		name       string
		retryAfter time.Duration
		retryable  bool
		failures   int
		outcomes   []string
		elapsed    time.Duration
		wantErr    error
	}{
		{"backoff", NoRetryAfter, true, 2, []string{outcomeRetry, outcomeRetry, outcomeSuccess}, 300 * time.Millisecond, nil},
		{"exhausted", NoRetryAfter, true, 3, []string{outcomeRetry, outcomeRetry, outcomeExhausted}, 300 * time.Millisecond, failure},
		{"permanent", NoRetryAfter, false, 1, nil, 0, failure},
		{"zero delay", 0, true, 1, []string{outcomeRetry, outcomeSuccess}, 0, nil},
		{"delay exceeds budget", 2 * time.Second, true, 1, []string{outcomeExhausted}, 0, failure},
		{"delay equals remaining budget", 500 * time.Millisecond, true, 2, []string{outcomeRetry, outcomeExhausted}, 500 * time.Millisecond, failure},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newTestRetry(t, test.outcomes...)
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				start := time.Now()
				calls := 0
				err := r.Do(ctx, testOperation, func(context.Context) error {
					calls++
					if calls <= test.failures {
						return failure
					}
					return nil
				}, func(error) (time.Duration, bool) {
					return test.retryAfter, test.retryable
				})
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("Do returned %v, want %v", err, test.wantErr)
				}
				if calls != max(1, len(test.outcomes)) {
					t.Errorf("unexpected number of attempts: %d", calls)
				}
				if elapsed := time.Since(start); elapsed != test.elapsed {
					t.Errorf("elapsed %s, want %s", elapsed, test.elapsed)
				}
			})
		})
	}
}

func TestRetryCancellationDuringBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newTestRetry(t)
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		start := time.Now()
		go func() {
			result <- r.Do(ctx, testOperation, func(context.Context) error {
				return errors.New("unavailable")
			}, func(error) (time.Duration, bool) {
				return NoRetryAfter, true
			})
		}()
		synctest.Wait()
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) || time.Since(start) != 0 {
			t.Fatalf("elapsed %s, error %v", time.Since(start), err)
		}
	})
}

func newTestRetry(t *testing.T, outcomes ...string) *Retry {
	t.Helper()
	metrics := NewMockmetrics(gomock.NewController(t))
	expected := make([]any, len(outcomes))
	for i, outcome := range outcomes {
		expected[i] = metrics.EXPECT().RetryAttempt(gomock.Any(), testOperation, outcome)
	}
	gomock.InOrder(expected...)
	policy := Policy{MaxAttempts: 3, Initial: 100 * time.Millisecond, Max: time.Second, Multiplier: 2}
	return New(policy, slog.New(slog.DiscardHandler), metrics)
}
