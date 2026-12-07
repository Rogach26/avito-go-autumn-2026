package processedcommand

import (
	"context"
	"fmt"

	"github.com/Masterminds/squirrel"
	"github.com/google/uuid"
)

func (r *Repository) Save(ctx context.Context, commandID, tripID uuid.UUID) (bool, error) {
	query, args, err := squirrel.
		Insert("processed_commands").
		Columns("command_id", "trip_id").
		Values(commandID, tripID).
		Suffix("ON CONFLICT (command_id) DO NOTHING").
		PlaceholderFormat(squirrel.Dollar).
		ToSql()
	if err != nil {
		return false, fmt.Errorf("build save processed command query: %w", err)
	}

	queryContext, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	result, err := executor(queryContext, r.pool).Exec(queryContext, query, args...)
	if err != nil {
		return false, fmt.Errorf("save processed command: %w", err)
	}
	return result.RowsAffected() == 1, nil
}
