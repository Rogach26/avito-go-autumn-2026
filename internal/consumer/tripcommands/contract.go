package tripcommands

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
	"github.com/Rogach26/avito-go-autumn-2026/internal/usecase/trip/createcommand"
)

//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}

type (
	consumerClient interface {
		PollFetches(ctx context.Context) kgo.Fetches
		CommitRecords(ctx context.Context, records ...*kgo.Record) error
		SetOffsets(offsets map[string]map[int32]kgo.EpochOffset)
		AllowRebalance()
		LeaveGroupContext(ctx context.Context) error
		Close()
	}

	recordHandler interface {
		Process(ctx context.Context, record *kgo.Record) error
	}

	createCommandUseCase interface {
		Execute(ctx context.Context, commandID uuid.UUID, request model.CreateTripRequest) (model.Trip, createcommand.Result, error)
	}

	dlqWriter interface {
		Write(ctx context.Context, record *kgo.Record) error
	}

	metrics interface {
		CommandConsumed(ctx context.Context, result string)
		PublishFinished(ctx context.Context, destination string, duration time.Duration)
		SetConsumerLag(value int64)
	}
)
