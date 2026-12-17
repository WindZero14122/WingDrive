package main

import (
	"crypto/rand"
	"encoding/hex"
)

type jobChange struct {
	Index int
	Item  transferView
}

type jobDelta struct {
	Cursor                     string
	Count                      int
	UploadBytes, DownloadBytes int64
	Full                       *[]transferView `json:",omitempty"`
	Changes                    []jobChange     `json:",omitempty"`
}

func (t *transfer) view() transferView {
	v := t.transferView
	v.CanOpen = v.canOpen()
	if t.Upload && t.State == "running" {
		v.Done = min(t.Size, t.Done+t.sent)
	}
	return v
}

// Called under q.mu. A cursor acknowledges one specific ordered snapshot on
// this helper's single desktop pipe. Lost replies and new queues force a reset.
func (q *transferQueue) jobReply(r request) any {
	delta := r.Op == "jobs" && r.Delta
	items := visibleJobs(q.items)
	result := jobDelta{Count: len(items), UploadBytes: q.traffic.upload, DownloadBytes: q.traffic.download}
	reset := !delta || q.cursor == "" || r.Cursor != q.cursor || len(q.previous) != len(items)
	if !reset {
		for i, t := range items {
			if q.previous[i].Key != t.Key {
				reset = true
				break
			}
			v := t.view()
			if q.previous[i] != v {
				result.Changes = append(result.Changes, jobChange{i, v})
			}
		}
	}
	if reset {
		views := make([]transferView, len(items))
		for i, t := range items {
			views[i] = t.view()
		}
		if !delta {
			q.cursor = ""
			q.previous = nil
			return views
		}
		result.Full = &views
		result.Changes = nil
		q.previous = append(q.previous[:0], views...)
	} else {
		for _, c := range result.Changes {
			q.previous[c.Index] = c.Item
		}
	}
	if reset || len(result.Changes) > 0 {
		var token [16]byte
		rand.Read(token[:])
		q.cursor = hex.EncodeToString(token[:])
	}
	result.Cursor = q.cursor
	return result
}
