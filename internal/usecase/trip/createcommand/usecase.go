package createcommand

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	tripdomain "github.com/Rogach26/avito-go-autumn-2026/internal/domain/trip"
	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

type Result string

const (
	ResultCreated   Result = "created"
	ResultDuplicate Result = "duplicate"
)

var errConcurrentDuplicate = errors.New("command was processed concurrently")

type UseCase struct {
	repository commandRepository
	creator    tripCreator
	txManager  txManager
}

func New(repository commandRepository, creator tripCreator, txManager txManager) *UseCase {
	return &UseCase{repository: repository, creator: creator, txManager: txManager}
}

func (u *UseCase) Execute(
	ctx context.Context,
	commandID uuid.UUID,
	request model.CreateTripRequest,
) (model.Trip, Result, error) {
	var created model.Trip
	result := ResultCreated

	err := u.txManager.Do(ctx, func(txContext context.Context) error {
		_, exists, err := u.repository.Find(txContext, commandID)
		if err != nil {
			return err
		}
		if exists {
			result = ResultDuplicate
			return nil
		}

		created, err = u.creator.Execute(txContext, request)
		if err != nil {
			return err
		}

		inserted, err := u.repository.Save(txContext, commandID, created.ID)
		if err != nil {
			return err
		}
		if !inserted {
			return errConcurrentDuplicate
		}
		return nil
	})
	if errors.Is(err, errConcurrentDuplicate) {
		return model.Trip{}, ResultDuplicate, nil
	}
	if errors.Is(err, tripdomain.ErrDriverBusy) {
		_, exists, findErr := u.repository.Find(ctx, commandID)
		if findErr != nil {
			err = errors.Join(err, fmt.Errorf("recheck processed command: %w", findErr))
		} else if exists {
			return model.Trip{}, ResultDuplicate, nil
		}
	}
	if err != nil {
		return model.Trip{}, "", fmt.Errorf("create trip from command: %w", err)
	}
	return created, result, nil
}
