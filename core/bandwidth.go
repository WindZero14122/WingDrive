package main

import (
	"context"
	"io"
	"sync"
	"time"
)

type limits struct{ Parallel, UpKiB, DownKiB int }

func (l limits) valid() bool {
	return l.Parallel >= 1 && l.Parallel <= 8 && l.UpKiB >= 0 && l.DownKiB >= 0 && l.UpKiB <= 1048576 && l.DownKiB <= 1048576
}

// A shared clock per direction bounds total throughput, not just each worker.
type pacer struct {
	mu      sync.Mutex
	rate    int64
	next    time.Time
	changed chan struct{}
}

func (p *pacer) set(kib int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.changed != nil {
		close(p.changed)
	}
	p.changed = make(chan struct{})
	p.rate = int64(kib) * 1024
	p.next = time.Time{}
}

func (p *pacer) take(ctx context.Context, n int) (int, error) {
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		p.mu.Lock()
		if p.rate == 0 || n == 0 {
			p.mu.Unlock()
			return n, nil
		}
		wait := time.Until(p.next)
		if wait <= 0 {
			count := min(n, int(p.rate/10))
			p.next = time.Now().Add(time.Duration(int64(count) * int64(time.Second) / p.rate))
			p.mu.Unlock()
			return count, nil
		}
		change := p.changed
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-change:
		case <-time.After(wait):
		}
	}
}

type pacedReader struct {
	ctx   context.Context
	pacer *pacer
	src   io.Reader
	sent  func(int)
}

func (r pacedReader) Read(buf []byte) (int, error) {
	n, err := r.pacer.take(r.ctx, len(buf))
	if err != nil {
		return 0, err
	}
	n, err = r.src.Read(buf[:n])
	if n > 0 && r.sent != nil {
		r.sent(n)
	}
	return n, err
}
