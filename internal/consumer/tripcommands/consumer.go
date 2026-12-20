package tripcommands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type Consumer struct {
	client         consumerClient
	handler        recordHandler
	reportLag      func(context.Context)
	logger         *slog.Logger
	tracer         trace.Tracer
	requestTimeout time.Duration

	pollCancel       context.CancelFunc
	processingCancel context.CancelFunc
	done             chan struct{}
}

func NewConsumer(
	client consumerClient,
	handler recordHandler,
	reportLag func(context.Context),
	logger *slog.Logger,
	tracerProvider trace.TracerProvider,
	requestTimeout time.Duration,
) *Consumer {
	return &Consumer{
		client:         client,
		handler:        handler,
		reportLag:      reportLag,
		logger:         logger,
		tracer:         tracerProvider.Tracer("trip-service/consumer/tripcommands"),
		requestTimeout: requestTimeout,
		done:           make(chan struct{}),
	}
}

func (c *Consumer) Start(ctx context.Context) {
	pollContext, pollCancel := context.WithCancel(ctx)
	processingContext, processingCancel := context.WithCancel(context.WithoutCancel(ctx))
	c.pollCancel = pollCancel
	c.processingCancel = processingCancel
	go func() {
		defer processingCancel()
		defer close(c.done)
		lagDone := make(chan struct{})
		go func() {
			defer close(lagDone)
			c.reportLag(pollContext)
		}()
		c.run(pollContext, processingContext)
		<-lagDone
	}()
	c.logger.Info("trip command consumer started")
}

func (c *Consumer) Shutdown(ctx context.Context) error {
	if c.pollCancel != nil {
		c.pollCancel()
	}
	select {
	case <-c.done:
	case <-ctx.Done():
		if c.processingCancel != nil {
			c.processingCancel()
		}
		c.client.AllowRebalance()
	}

	leaveError := c.client.LeaveGroupContext(ctx)
	clientClosed := make(chan struct{})
	go func() {
		c.client.Close()
		close(clientClosed)
	}()
	select {
	case <-clientClosed:
	case <-ctx.Done():
	}
	if leaveError != nil {
		leaveError = fmt.Errorf("leave trip command consumer group: %w", leaveError)
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(fmt.Errorf("shutdown trip command consumer: %w", err), leaveError)
	}
	if leaveError != nil {
		return leaveError
	}
	c.logger.Info("trip command consumer stopped")
	return nil
}

func (c *Consumer) run(pollContext, processingContext context.Context) {
	for {
		fetches := c.client.PollFetches(pollContext)
		if pollContext.Err() != nil {
			c.client.AllowRebalance()
			return
		}
		for _, fetchError := range fetches.Errors() {
			c.logger.ErrorContext(pollContext, "consume trip commands",
				"topic", fetchError.Topic,
				"partition", fetchError.Partition,
				"error", fetchError.Err,
			)
		}

		c.processFetches(processingContext, pollContext, fetches)
	}
}

func (c *Consumer) processFetches(processingContext, pollContext context.Context, fetches kgo.Fetches) {
	var workers sync.WaitGroup
	var failedMu sync.Mutex
	failedOffsets := make(map[string]map[int32]kgo.EpochOffset)

	fetches.EachPartition(func(partition kgo.FetchTopicPartition) {
		if partition.Err != nil || len(partition.Records) == 0 {
			return
		}
		workers.Add(1)
		go func() {
			defer workers.Done()
			failed := c.processPartition(processingContext, pollContext, partition)
			if failed == nil {
				return
			}
			failedMu.Lock()
			if failedOffsets[failed.Topic] == nil {
				failedOffsets[failed.Topic] = make(map[int32]kgo.EpochOffset)
			}
			failedOffsets[failed.Topic][failed.Partition] = kgo.EpochOffset{
				Epoch:  failed.LeaderEpoch,
				Offset: failed.Offset,
			}
			failedMu.Unlock()
		}()
	})
	workers.Wait()
	if len(failedOffsets) > 0 && pollContext.Err() == nil {
		c.client.SetOffsets(failedOffsets)
	}
	c.client.AllowRebalance()
}

func (c *Consumer) processPartition(
	processingContext context.Context,
	pollContext context.Context,
	partition kgo.FetchTopicPartition,
) *kgo.Record {
	for _, record := range partition.Records {
		recordContext, span := c.tracer.Start(
			processingContext,
			"consume "+record.Topic,
			trace.WithNewRoot(),
			trace.WithSpanKind(trace.SpanKindConsumer),
			trace.WithAttributes(
				attribute.String("messaging.system", "kafka"),
				attribute.String("messaging.destination.name", record.Topic),
				attribute.String("messaging.operation.name", "process"),
				attribute.Int("messaging.kafka.partition", int(record.Partition)),
				attribute.Int64("kafka.offset", record.Offset),
			),
		)

		if err := c.handler.Process(recordContext, record); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			span.End()
			c.logger.ErrorContext(recordContext, "process trip command",
				"topic", record.Topic,
				"partition", record.Partition,
				"offset", record.Offset,
				"error", err,
			)
			return record
		}
		commitContext, cancel := context.WithTimeout(recordContext, c.requestTimeout)
		err := c.client.CommitRecords(commitContext, record)
		cancel()
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			span.End()
			if !errors.Is(err, context.Canceled) {
				c.logger.ErrorContext(recordContext, "commit trip command offset",
					"topic", record.Topic,
					"partition", record.Partition,
					"offset", record.Offset,
					"error", err,
				)
			}
			return record
		}
		span.End()

		select {
		case <-pollContext.Done():
			return nil
		default:
		}
	}
	return nil
}
