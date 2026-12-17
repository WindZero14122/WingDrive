package main

import (
	"context"
	"io"
	"math"
)

// Transfer traffic is process-local to one authenticated queue. Unlike job
// progress it never includes a checkpoint, an instant-upload hit, or bytes
// reread from existing partial files. A retried HTTP body counts as traffic.
type transferTraffic struct {
	upload, download int64
	bulkUpload       map[string]int64
}

func addTransferBytes(total int64, n int) int64 {
	if n <= 0 {
		return total
	}
	if total > math.MaxInt64-int64(n) {
		return math.MaxInt64
	}
	return total + int64(n)
}

func (q *transferQueue) uploadBodyReader(ctx context.Context, t *transfer, body io.Reader) io.Reader {
	return pacedReader{ctx, &q.up, body, func(n int) {
		q.mu.Lock()
		defer q.mu.Unlock()
		t.sent += int64(n)
		q.traffic.upload = addTransferBytes(q.traffic.upload, n)
		if t.BulkID != "" {
			if q.traffic.bulkUpload == nil {
				q.traffic.bulkUpload = make(map[string]int64)
			}
			q.traffic.bulkUpload[t.BulkID] = addTransferBytes(q.traffic.bulkUpload[t.BulkID], n)
		}
	}}
}

func (q *transferQueue) downloadBodyReader(ctx context.Context, body io.Reader) io.Reader {
	return pacedReader{ctx, &q.down, body, func(n int) {
		q.mu.Lock()
		q.traffic.download = addTransferBytes(q.traffic.download, n)
		q.mu.Unlock()
	}}
}
