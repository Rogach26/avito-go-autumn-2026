package processedcommand

import (
	"context"
	"errors"
	"fmt"

	"github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *Repository) Find(ctx context.Context, commandID uuid.UUID) (uuid.UUID, bool, error) {
	query, args, err := squirrel.
		Select("trip_id").
		From("processed_commands").
		Where(squirrel.Eq{"command_id": commandID}).
		PlaceholderFormat(squirrel.Dollar).
		ToSql()
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("build find processed command query: %w", err)
	}

	queryContext, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	var tripID uuid.UUID
	err = executor(queryContext, r.pool).QueryRow(queryContext, query, args...).Scan(&tripID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("find processed command: %w", err)
	}
	return tripID, true, nil
}
