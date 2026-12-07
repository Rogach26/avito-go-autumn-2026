package createcommand

import (
	"context"

	"github.com/google/uuid"

	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}

type (
	commandRepository interface {
		Find(ctx context.Context, commandID uuid.UUID) (uuid.UUID, bool, error)
		Save(ctx context.Context, commandID, tripID uuid.UUID) (bool, error)
	}

	tripCreator interface {
		Execute(ctx context.Context, request model.CreateTripRequest) (model.Trip, error)
	}

	txManager interface {
		Do(ctx context.Context, fn func(ctx context.Context) error) error
	}
)
