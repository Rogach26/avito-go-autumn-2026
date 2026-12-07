//go:build integration

package processedcommand_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/postgres/transaction"
	"github.com/Rogach26/avito-go-autumn-2026/internal/repository/processedcommand"
)

const queryTimeout = 3 * time.Second

func TestRepositorySaveFindAndRollback(t *testing.T) {
	pool := newPool(t)
	repository := processedcommand.NewRepository(pool, queryTimeout)
	tripID := insertTrip(t, pool)
	commandID := uuid.New()

	inserted, err := repository.Save(t.Context(), commandID, tripID)
	if err != nil {
		t.Fatalf("save command: %v", err)
	}
	if !inserted {
		t.Fatal("first command insert reported duplicate")
	}
	savedTripID, found, err := repository.Find(t.Context(), commandID)
	if err != nil || !found || savedTripID != tripID {
		t.Fatalf("find command: trip_id=%s found=%v err=%v", savedTripID, found, err)
	}
	inserted, err = repository.Save(t.Context(), commandID, tripID)
	if err != nil || inserted {
		t.Fatalf("duplicate save: inserted=%v err=%v", inserted, err)
	}

	rolledBackID := uuid.New()
	txManager := transaction.NewManager(pool, queryTimeout, slog.New(slog.NewTextHandler(io.Discard, nil)))
	want := errors.New("rollback")
	err = txManager.Do(t.Context(), func(ctx context.Context) error {
		if _, saveErr := repository.Save(ctx, rolledBackID, tripID); saveErr != nil {
			return saveErr
		}
		return want
	})
	if !errors.Is(err, want) {
		t.Fatalf("transaction error = %v, want %v", err, want)
	}
	_, found, err = repository.Find(t.Context(), rolledBackID)
	if err != nil || found {
		t.Fatalf("rolled back command: found=%v err=%v", found, err)
	}
}

func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), queryTimeout)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("ping database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func insertTrip(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	ctx, cancel := context.WithTimeout(t.Context(), queryTimeout)
	defer cancel()
	_, err := pool.Exec(ctx, `INSERT INTO trips (
        id, user_id, driver_id, start_latitude, start_longitude,
        end_latitude, end_longitude, price, status, started_at
    ) VALUES ($1, $2, $3, 59.9398, 30.3146, 59.9290, 30.3626, 1450, 'active', now())`,
		id, uuid.New(), uuid.New(),
	)
	if err != nil {
		t.Fatalf("insert trip: %v", err)
	}
	t.Cleanup(func() {
		cleanupContext, cleanupCancel := context.WithTimeout(context.Background(), queryTimeout)
		defer cleanupCancel()
		if _, cleanupErr := pool.Exec(cleanupContext, "DELETE FROM trips WHERE id = $1", id); cleanupErr != nil {
			t.Errorf("cleanup trip: %v", cleanupErr)
		}
	})
	return id
}
