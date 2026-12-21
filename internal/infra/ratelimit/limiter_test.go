package ratelimit

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestLimiterRefillRate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := New(10, 1)
		if !limiter.Allow() {
			t.Fatal("expected an initial token")
		}

		allowed := 0
		for range 100 {
			<-time.After(10 * time.Millisecond)
			if limiter.Allow() {
				allowed++
			}
		}
		if allowed != 10 {
			t.Fatalf("allowed %d requests in one second, want 10", allowed)
		}
	})
}

func TestLimiterBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const burst = 3
		limiter := New(10, burst)
		<-time.After(time.Second)
		for i := range burst {
			if !limiter.Allow() {
				t.Fatalf("rejected request %d within burst", i+1)
			}
		}
		if limiter.Allow() {
			t.Fatal("allowed more requests than burst")
		}
	})
}

func TestLimiterConcurrentCalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const burst = 20
		limiter := New(10, burst)
		var allowed atomic.Int32
		for range 100 {
			go func() {
				if limiter.Allow() {
					allowed.Add(1)
				}
			}()
		}
		synctest.Wait()
		if got := allowed.Load(); got != burst {
			t.Fatalf("allowed %d concurrent requests, want %d", got, burst)
		}
	})
}
