package kafka

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/retry"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/telemetry"
)

func TestConcurrentPublishContexts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, err := kgo.NewClient(kgo.Dialer(func(ctx context.Context, _, _ string) (net.Conn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}))
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		metrics, err := telemetry.NewResilienceMetrics(noop.Meter{})
		if err != nil {
			t.Fatal(err)
		}
		policy := retry.Policy{MaxAttempts: 2, Initial: time.Millisecond, Max: time.Second, Multiplier: 2}
		producer := &Producer{
			client:         client,
			requestTimeout: time.Second,
			retry:          retry.New(policy, slog.New(slog.DiscardHandler), metrics),
		}
		write := func(ctx context.Context) <-chan error {
			done := make(chan error, 1)
			go func() { done <- producer.Write(ctx, &kgo.Record{Topic: "events"}) }()
			synctest.Wait()
			return done
		}

		start := time.Now()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		first := write(ctx)
		second := write(t.Context())
		short, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer stop()
		if err := <-write(short); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 100*time.Millisecond {
			t.Fatalf("short publish: %v after %v", err, time.Since(start))
		}
		cancel()
		if err := <-first; !errors.Is(err, context.Canceled) || time.Since(start) != 100*time.Millisecond {
			t.Fatalf("canceled publish: %v after %v", err, time.Since(start))
		}
		if err := <-second; !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Second {
			t.Fatalf("independent publish: %v after %v", err, time.Since(start))
		}
	})
}

func TestClassifyPublishErrorWithActiveContext(t *testing.T) {
	for _, test := range []struct {
		err   error
		retry bool
	}{
		{context.DeadlineExceeded, true},
		{context.Canceled, true},
		{kerr.NotEnoughReplicas, true},
		{kgo.ErrRecordTimeout, true},
		{kgo.ErrRecordRetries, true},
		{net.ErrClosed, true},
		{io.EOF, true},
		{io.ErrUnexpectedEOF, true},
		{syscall.ECONNREFUSED, true},
		{syscall.ECONNRESET, true},
		{kerr.TopicAuthorizationFailed, false},
		{kerr.MessageTooLarge, false},
	} {
		_, retryable := classifyPublishError(fmt.Errorf("publish: %w", test.err))
		if retryable != test.retry {
			t.Errorf("%v: retry = %t, want %t", test.err, retryable, test.retry)
		}
	}
}
