package tripcommands

import (
	"context"
	"sync"

	"github.com/twmb/franz-go/pkg/kgo"
)

type ConsumerLag struct {
	mu         sync.Mutex
	partitions map[int32]int64
	record     func(int64)
}

func NewConsumerLag(record func(int64)) *ConsumerLag {
	return &ConsumerLag{partitions: make(map[int32]int64), record: record}
}

func (l *ConsumerLag) fetched(ctx context.Context, fetches kgo.Fetches) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if ctx.Err() != nil {
		return
	}

	fetches.EachPartition(func(partition kgo.FetchTopicPartition) {
		if partition.Err == nil && len(partition.Records) > 0 {
			l.partitions[partition.Partition] = partition.HighWatermark - partition.Records[0].Offset
		}
	})
	l.publish()
}

func (l *ConsumerLag) committed(record *kgo.Record, highWatermark int64) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.partitions[record.Partition]; exists {
		l.partitions[record.Partition] = highWatermark - record.Offset - 1
		l.publish()
	}
}

func (l *ConsumerLag) RemovePartitions(_ context.Context, _ *kgo.Client, partitions map[string][]int32) {
	l.mu.Lock()
	defer l.mu.Unlock()

	for _, revoked := range partitions {
		for _, partition := range revoked {
			delete(l.partitions, partition)
		}
	}
	l.publish()
}

func (l *ConsumerLag) publish() {
	var total int64
	for _, lag := range l.partitions {
		total += lag
	}
	l.record(total)
}
