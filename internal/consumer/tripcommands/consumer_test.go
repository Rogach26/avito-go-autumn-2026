package tripcommands

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/mock/gomock"
)

const consumerTopic = "trip.commands.v1"

func TestProcessFetchesRewindsHandlerFailure(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	client := NewMockconsumerClient(ctrl)
	handler := NewMockrecordHandler(ctrl)
	metrics := NewMockmetrics(ctrl)
	consumer := newTestConsumer(client, handler, metrics)
	record := testRecord()
	wantOffsets := map[string]map[int32]kgo.EpochOffset{
		record.Topic: {
			record.Partition: {Epoch: record.LeaderEpoch, Offset: record.Offset},
		},
	}

	handler.EXPECT().Process(gomock.Any(), gomock.Any()).Return(errors.New("DLQ unavailable"))
	metrics.EXPECT().SetConsumerLag(int64(1))
	gomock.InOrder(
		client.EXPECT().SetOffsets(wantOffsets),
		client.EXPECT().AllowRebalance(),
	)

	consumer.processFetches(t.Context(), t.Context(), testFetches(record))
}

func TestProcessFetchesBoundsCommitAndRewindsFailure(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	client := NewMockconsumerClient(ctrl)
	handler := NewMockrecordHandler(ctrl)
	metrics := NewMockmetrics(ctrl)
	consumer := newTestConsumer(client, handler, metrics)
	record := testRecord()
	wantOffsets := map[string]map[int32]kgo.EpochOffset{
		record.Topic: {
			record.Partition: {Epoch: record.LeaderEpoch, Offset: record.Offset},
		},
	}

	handler.EXPECT().Process(gomock.Any(), gomock.Any()).Return(nil)
	metrics.EXPECT().SetConsumerLag(int64(1))
	client.EXPECT().CommitRecords(gomock.Any(), record).DoAndReturn(
		func(ctx context.Context, _ ...*kgo.Record) error {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("commit context has no deadline")
			}
			return context.DeadlineExceeded
		},
	)
	gomock.InOrder(
		client.EXPECT().SetOffsets(wantOffsets),
		client.EXPECT().AllowRebalance(),
	)

	consumer.processFetches(t.Context(), t.Context(), testFetches(record))
}

func TestProcessFetchesReportsLagUntilPartitionRevoked(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	client := NewMockconsumerClient(ctrl)
	handler := NewMockrecordHandler(ctrl)
	metrics := NewMockmetrics(ctrl)
	consumer := newTestConsumer(client, handler, metrics)
	record := testRecord()
	next := *record
	next.Offset++
	other := testRecord()
	other.Partition++
	pollContext, cancel := context.WithCancel(t.Context())
	defer cancel()

	gomock.InOrder(
		metrics.EXPECT().SetConsumerLag(int64(1)),
		metrics.EXPECT().SetConsumerLag(int64(3)),
		handler.EXPECT().Process(gomock.Any(), record).Return(nil),
		client.EXPECT().CommitRecords(gomock.Any(), record).Return(nil),
		metrics.EXPECT().SetConsumerLag(int64(2)),
		handler.EXPECT().Process(gomock.Any(), &next).Return(errors.New("DLQ unavailable")),
		client.EXPECT().SetOffsets(map[string]map[int32]kgo.EpochOffset{
			next.Topic: {next.Partition: {Epoch: next.LeaderEpoch, Offset: next.Offset}},
		}),
		client.EXPECT().AllowRebalance(),
		metrics.EXPECT().SetConsumerLag(int64(1)),
	)
	consumer.lag.fetched(pollContext, testFetches(other))
	consumer.processFetches(t.Context(), pollContext, testFetches(record, &next))
	cancel()
	consumer.lag.RemovePartitions(t.Context(), nil, map[string][]int32{next.Topic: {next.Partition}})
	consumer.lag.fetched(pollContext, testFetches(&next))
	consumer.lag.committed(&next, next.Offset+1)
}

func TestShutdownClosesClientAfterDeadline(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	client := NewMockconsumerClient(ctrl)
	consumer := newTestConsumer(client, NewMockrecordHandler(ctrl), NewMockmetrics(ctrl))
	processingContext, processingCancel := context.WithCancel(context.Background())
	consumer.processingCancel = processingCancel

	shutdownContext, shutdownCancel := context.WithCancel(context.Background())
	shutdownCancel()
	clientClosed := make(chan struct{})
	gomock.InOrder(
		client.EXPECT().AllowRebalance(),
		client.EXPECT().LeaveGroupContext(shutdownContext).Return(context.Canceled),
		client.EXPECT().Close().Do(func() { close(clientClosed) }),
	)
	err := consumer.Shutdown(shutdownContext)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown error = %v, want context cancellation", err)
	}
	if !errors.Is(processingContext.Err(), context.Canceled) {
		t.Fatal("processing context was not canceled")
	}
	select {
	case <-clientClosed:
	case <-time.After(time.Second):
		t.Fatal("Kafka client was not closed")
	}
}

func TestShutdownReturnsWhileClientCloseIsBlocked(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	client := NewMockconsumerClient(ctrl)
	consumer := newTestConsumer(client, NewMockrecordHandler(ctrl), NewMockmetrics(ctrl))
	close(consumer.done)

	shutdownContext, cancel := context.WithCancel(t.Context())
	defer cancel()
	closeStarted := make(chan struct{})
	releaseClose := make(chan struct{})
	defer close(releaseClose)
	gomock.InOrder(
		client.EXPECT().LeaveGroupContext(shutdownContext).Return(nil),
		client.EXPECT().Close().Do(func() {
			close(closeStarted)
			<-releaseClose
		}),
	)
	result := make(chan error, 1)
	go func() { result <- consumer.Shutdown(shutdownContext) }()
	select {
	case <-closeStarted:
	case <-time.After(time.Second):
		t.Fatal("Kafka client close did not start")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("shutdown error = %v, want context cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown waited for the blocked Kafka client close")
	}
}

func TestShutdownLeavesGroupAfterCanceledPoll(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	client := NewMockconsumerClient(ctrl)
	consumer := newTestConsumer(client, NewMockrecordHandler(ctrl), NewMockmetrics(ctrl))
	gomock.InOrder(
		client.EXPECT().PollFetches(gomock.Any()).DoAndReturn(func(ctx context.Context) kgo.Fetches {
			<-ctx.Done()
			return kgo.NewErrFetch(ctx.Err())
		}),
		client.EXPECT().AllowRebalance(),
		client.EXPECT().LeaveGroupContext(gomock.Any()).Return(nil),
		client.EXPECT().Close(),
	)

	consumer.Start(t.Context())
	shutdownContext, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := consumer.Shutdown(shutdownContext); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
}

func newTestConsumer(client consumerClient, handler recordHandler, metrics metrics) *Consumer {
	return NewConsumer(
		client,
		handler,
		NewConsumerLag(metrics.SetConsumerLag),
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		noop.NewTracerProvider(),
		time.Second,
	)
}

func testRecord() *kgo.Record {
	return &kgo.Record{
		Topic:       consumerTopic,
		Partition:   2,
		Offset:      17,
		LeaderEpoch: 4,
		Value:       []byte("{}"),
	}
}

func testFetches(records ...*kgo.Record) kgo.Fetches {
	record := records[0]
	return kgo.Fetches{{Topics: []kgo.FetchTopic{{
		Topic: record.Topic,
		Partitions: []kgo.FetchPartition{{
			Partition:     record.Partition,
			HighWatermark: records[len(records)-1].Offset + 1,
			Records:       records,
		}},
	}}}}
}
