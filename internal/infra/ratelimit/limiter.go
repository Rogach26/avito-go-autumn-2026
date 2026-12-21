package ratelimit

import (
	"sync"
	"time"
)

type Limiter struct {
	mu     sync.Mutex
	rps    float64
	burst  float64
	tokens float64
	last   time.Time
}

func New(rps, burst int) *Limiter {
	return &Limiter{
		rps:    float64(rps),
		burst:  float64(burst),
		tokens: float64(burst),
		last:   time.Now(),
	}
}

func (l *Limiter) Allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	available := min(l.burst, l.tokens+now.Sub(l.last).Seconds()*l.rps)
	if available < 1 {
		return false
	}
	l.tokens = available - 1
	l.last = now
	return true
}
