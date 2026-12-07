package tripevents

import (
	"context"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}

type (
	writer interface {
		Write(ctx context.Context, record *kgo.Record) error
	}

	metrics interface {
		PublishFinished(ctx context.Context, destination string, duration time.Duration)
		EventPublished(ctx context.Context, eventType, result string)
	}
)
