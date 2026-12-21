package cache_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"

	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/cache"
	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestGetAndInvalidate(t *testing.T) {
	ctrl := gomock.NewController(t)
	repository := NewMocktripRepository(ctrl)
	metrics := NewMockmetrics(ctrl)
	c := cache.New(repository, metrics, 2, 5, time.Minute)
	id := uuid.UUID{1}
	position := time.Now()
	before := model.Trip{ID: id, Status: model.TripStatusActive, LastPositionAt: &position}
	after := model.Trip{ID: id, Status: model.TripStatusCompleted}
	gomock.InOrder(
		repository.EXPECT().Get(gomock.Any(), id).Return(before, nil),
		repository.EXPECT().Get(gomock.Any(), id).Return(after, nil),
	)
	metrics.EXPECT().CacheRequest(gomock.Any(), "miss").Times(2)
	metrics.EXPECT().CacheRequest(gomock.Any(), "hit")
	metrics.EXPECT().CacheSizeChanged(int64(1)).Times(2)
	metrics.EXPECT().CacheSizeChanged(int64(-1))

	first := getTrip(t, c, id)
	*first.LastPositionAt = time.Time{}
	if trip := getTrip(t, c, id); trip.LastPositionAt.IsZero() {
		t.Fatal("returned trip shares its position timestamp with the cache")
	}
	c.Invalidate(id)
	if trip := getTrip(t, c, id); trip.Status != model.TripStatusCompleted {
		t.Fatalf("status after invalidation: %s", trip.Status)
	}
}

func TestLRUEvictsLeastRecentlyUsed(t *testing.T) {
	ctrl := gomock.NewController(t)
	repository := NewMocktripRepository(ctrl)
	metrics := NewMockmetrics(ctrl)
	c := cache.New(repository, metrics, 1, 2, time.Minute)
	first, second, third := uuid.UUID{1}, uuid.UUID{2}, uuid.UUID{3}
	for _, id := range []uuid.UUID{first, second, third, second} {
		repository.EXPECT().Get(gomock.Any(), id).Return(model.Trip{ID: id}, nil)
	}
	metrics.EXPECT().CacheRequest(gomock.Any(), "miss").Times(4)
	metrics.EXPECT().CacheRequest(gomock.Any(), "hit").Times(2)
	metrics.EXPECT().CacheEvicted(gomock.Any(), "size").Times(2)
	metrics.EXPECT().CacheSizeChanged(int64(1)).Times(4)
	metrics.EXPECT().CacheSizeChanged(int64(-1)).Times(2)

	for _, id := range []uuid.UUID{first, second, first, third, first, second} {
		getTrip(t, c, id)
	}
}

func TestTTL(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctrl := gomock.NewController(t)
		repository := NewMocktripRepository(ctrl)
		metrics := NewMockmetrics(ctrl)
		c := cache.New(repository, metrics, 2, 4, time.Minute)
		id := uuid.UUID{1}
		repository.EXPECT().Get(gomock.Any(), id).Return(model.Trip{ID: id}, nil).Times(2)
		metrics.EXPECT().CacheRequest(gomock.Any(), "miss").Times(2)
		metrics.EXPECT().CacheEvicted(gomock.Any(), "ttl").Times(2)
		metrics.EXPECT().CacheSizeChanged(int64(1)).Times(2)
		metrics.EXPECT().CacheSizeChanged(int64(-1)).Times(2)

		getTrip(t, c, id)
		<-time.After(time.Minute)
		getTrip(t, c, id)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go c.Run(ctx)
		synctest.Wait()
		<-time.After(time.Minute)
		synctest.Wait()
	})
}

func TestConcurrentMissesUseOneQuery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const readers = 100
		ctrl := gomock.NewController(t)
		repository := NewMocktripRepository(ctrl)
		metrics := NewMockmetrics(ctrl)
		c := cache.New(repository, metrics, 2, 10, time.Minute)
		id := uuid.UUID{1}
		release := make(chan struct{})
		repository.EXPECT().Get(gomock.Any(), id).DoAndReturn(func(context.Context, uuid.UUID) (model.Trip, error) {
			<-release
			return model.Trip{ID: id}, nil
		})
		metrics.EXPECT().CacheRequest(gomock.Any(), "miss").Times(readers)
		metrics.EXPECT().CacheSizeChanged(int64(1))

		for range readers {
			go func() {
				if trip, err := c.Get(t.Context(), id); err != nil || trip.ID != id {
					t.Errorf("get returned %v, %v", trip.ID, err)
				}
			}()
		}
		synctest.Wait()
		close(release)
		synctest.Wait()
	})
}

func TestInvalidationDuringLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctrl := gomock.NewController(t)
		repository := NewMocktripRepository(ctrl)
		metrics := NewMockmetrics(ctrl)
		c := cache.New(repository, metrics, 1, 1, time.Minute)
		id := uuid.UUID{1}
		release := make(chan struct{})
		repository.EXPECT().Get(gomock.Any(), id).DoAndReturn(func(context.Context, uuid.UUID) (model.Trip, error) {
			<-release
			return model.Trip{ID: id, Status: model.TripStatusActive}, nil
		})
		repository.EXPECT().Get(gomock.Any(), id).Return(model.Trip{ID: id, Status: model.TripStatusCompleted}, nil)
		metrics.EXPECT().CacheRequest(gomock.Any(), "miss").Times(3)
		metrics.EXPECT().CacheRequest(gomock.Any(), "hit")
		metrics.EXPECT().CacheSizeChanged(int64(1))

		go func() {
			if _, err := c.Get(t.Context(), id); err != nil {
				t.Error(err)
			}
		}()
		synctest.Wait()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := c.Get(ctx, id); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("waiting reader: %v", err)
		}
		c.Invalidate(id)
		getTrip(t, c, id)
		close(release)
		synctest.Wait()
		if trip := getTrip(t, c, id); trip.Status != model.TripStatusCompleted {
			t.Fatal("stale query overwrote the new trip")
		}
	})
}

func getTrip(t *testing.T, c *cache.Cache, id uuid.UUID) model.Trip {
	t.Helper()
	trip, err := c.Get(t.Context(), id)
	if err != nil || trip.ID != id {
		t.Fatalf("get %s returned %v, %v", id, trip.ID, err)
	}
	return trip
}
