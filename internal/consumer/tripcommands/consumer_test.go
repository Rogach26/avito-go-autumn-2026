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
	consumer := newTestConsumer(client, handler)
	record := testRecord()
	wantOffsets := map[string]map[int32]kgo.EpochOffset{
		record.Topic: {
			record.Partition: {Epoch: record.LeaderEpoch, Offset: record.Offset},
		},
	}

	handler.EXPECT().Process(gomock.Any(), gomock.Any()).Return(errors.New("DLQ unavailable"))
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
	consumer := newTestConsumer(client, handler)
	record := testRecord()
	wantOffsets := map[string]map[int32]kgo.EpochOffset{
		record.Topic: {
			record.Partition: {Epoch: record.LeaderEpoch, Offset: record.Offset},
		},
	}

	handler.EXPECT().Process(gomock.Any(), gomock.Any()).Return(nil)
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

func TestShutdownClosesClientAfterDeadline(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	client := NewMockconsumerClient(ctrl)
	consumer := newTestConsumer(client, NewMockrecordHandler(ctrl))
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
	consumer := newTestConsumer(client, NewMockrecordHandler(ctrl))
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
	consumer := newTestConsumer(client, NewMockrecordHandler(ctrl))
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

func newTestConsumer(client consumerClient, handler recordHandler) *Consumer {
	return NewConsumer(
		client,
		handler,
		func(context.Context) {},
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

func testFetches(record *kgo.Record) kgo.Fetches {
	return kgo.Fetches{{Topics: []kgo.FetchTopic{{
		Topic: record.Topic,
		Partitions: []kgo.FetchPartition{{
			Partition: record.Partition,
			Records:   []*kgo.Record{record},
		}},
	}}}}
}
