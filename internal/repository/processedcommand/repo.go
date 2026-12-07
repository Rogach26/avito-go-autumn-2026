package processedcommand

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/postgres/transaction"
)

type Repository struct {
	pool         *pgxpool.Pool
	queryTimeout time.Duration
}

func NewRepository(pool *pgxpool.Pool, queryTimeout time.Duration) *Repository {
	return &Repository{pool: pool, queryTimeout: queryTimeout}
}

func executor(ctx context.Context, fallback database) database {
	if dbTx, ok := transaction.FromContext(ctx); ok {
		return dbTx
	}
	return fallback
}
