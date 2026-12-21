package cache

import (
	"container/list"
	"context"
	"hash/crc32"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

type Cache struct {
	repository tripRepository
	metrics    metrics
	shards     []shard
	ttl        time.Duration
}

type shard struct {
	mu       sync.Mutex
	entries  map[uuid.UUID]*list.Element
	lru      list.List
	capacity int
	pending  map[uuid.UUID]*flight
}

type entry struct {
	trip      model.Trip
	expiresAt time.Time
}

type flight struct {
	done chan struct{}
	trip model.Trip
	err  error
}

func New(repository tripRepository, metrics metrics, shards, maxEntries int, ttl time.Duration) *Cache {
	c := &Cache{repository: repository, metrics: metrics, shards: make([]shard, shards), ttl: ttl}
	for i := range c.shards {
		s := &c.shards[i]
		s.entries = make(map[uuid.UUID]*list.Element)
		s.pending = make(map[uuid.UUID]*flight)
		s.capacity = maxEntries / shards
		if i < maxEntries%shards {
			s.capacity++
		}
	}
	return c
}

func (c *Cache) shard(id uuid.UUID) *shard {
	return &c.shards[uint64(crc32.ChecksumIEEE(id[:]))%uint64(len(c.shards))]
}

func (c *Cache) Get(ctx context.Context, id uuid.UUID) (model.Trip, error) {
	if err := ctx.Err(); err != nil {
		return model.Trip{}, err
	}
	s := c.shard(id)
	s.mu.Lock()
	if node := s.entries[id]; node != nil {
		item := node.Value.(entry)
		if time.Now().Before(item.expiresAt) {
			s.lru.MoveToFront(node)
			s.mu.Unlock()
			c.metrics.CacheRequest(ctx, "hit")
			return cloneTrip(item.trip), nil
		}
		c.remove(s, node)
		c.metrics.CacheEvicted(ctx, "ttl")
	}

	call, waiting := s.pending[id]
	if !waiting {
		call = &flight{done: make(chan struct{})}
		s.pending[id] = call
	}
	s.mu.Unlock()
	c.metrics.CacheRequest(ctx, "miss")
	if waiting {
		select {
		case <-ctx.Done():
			return model.Trip{}, ctx.Err()
		case <-call.done:
			return cloneTrip(call.trip), call.err
		}
	}

	call.trip, call.err = c.repository.Get(ctx, id)
	s.mu.Lock()
	if s.pending[id] == call {
		delete(s.pending, id)
		if call.err == nil {
			c.insert(ctx, s, call.trip)
		}
	}
	close(call.done)
	s.mu.Unlock()
	return cloneTrip(call.trip), call.err
}

func (c *Cache) insert(ctx context.Context, s *shard, trip model.Trip) {
	if len(s.entries) == s.capacity {
		c.remove(s, s.lru.Back())
		c.metrics.CacheEvicted(ctx, "size")
	}
	s.entries[trip.ID] = s.lru.PushFront(entry{trip: trip, expiresAt: time.Now().Add(c.ttl)})
	c.metrics.CacheSizeChanged(1)
}

func (c *Cache) remove(s *shard, node *list.Element) {
	item := s.lru.Remove(node).(entry)
	delete(s.entries, item.trip.ID)
	c.metrics.CacheSizeChanged(-1)
}

func (c *Cache) Invalidate(id uuid.UUID) {
	s := c.shard(id)
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.pending, id)
	if node := s.entries[id]; node != nil {
		c.remove(s, node)
	}
}

func (c *Cache) Run(ctx context.Context) {
	ticker := time.NewTicker(c.ttl)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			for i := range c.shards {
				c.expire(ctx, &c.shards[i], now)
			}
		}
	}
}

func (c *Cache) expire(ctx context.Context, s *shard, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, node := range s.entries {
		if !now.Before(node.Value.(entry).expiresAt) {
			c.remove(s, node)
			c.metrics.CacheEvicted(ctx, "ttl")
		}
	}
}

func cloneTrip(trip model.Trip) model.Trip {
	if trip.FinishedAt != nil {
		trip.FinishedAt = new(*trip.FinishedAt)
	}
	if trip.LastPositionAt != nil {
		trip.LastPositionAt = new(*trip.LastPositionAt)
	}
	return trip
}
