package main

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestJobDelta(t *testing.T) {
	q := transferQueue{}
	poll := func(cursor string) jobDelta {
		return q.jobReply(request{Op: "jobs", Delta: true, Cursor: cursor}).(jobDelta)
	}
	empty := poll("")
	if empty.Full == nil || len(*empty.Full) != 0 {
		t.Fatal("empty baseline")
	}
	for i := range maxJobs {
		q.items = append(q.items, &transfer{transferView: transferView{Key: fmt.Sprint(i), State: "paused", transferSpec: transferSpec{Local: "private.txt", Size: 100}}})
	}
	first := poll(empty.Cursor)
	if first.Full == nil || len(*first.Full) != maxJobs {
		t.Fatal("missing baseline")
	}
	idle := poll(first.Cursor)
	if idle.Full != nil || idle.Cursor != first.Cursor || len(idle.Changes) != 0 {
		t.Fatal("unchanged")
	}
	last := q.items[maxJobs-1]
	last.Upload = true
	last.State = "running"
	last.Done = 20
	last.sent = 10
	change := poll(idle.Cursor)
	if len(change.Changes) != 1 || change.Changes[0].Index != maxJobs-1 || change.Changes[0].Item.Done != 30 || (*first.Full)[maxJobs-1].Done != 0 {
		t.Fatal("incorrect progress")
	}
	for _, v := range []jobDelta{first, idle, change} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("reply %d bytes", len(b))
		if v.Full == nil && len(b) > 512 {
			t.Fatal("oversized delta")
		}
	}
	retry := poll(idle.Cursor)
	if retry.Full == nil {
		t.Fatal("lost response")
	}
	q.items[0], q.items[1] = q.items[1], q.items[0]
	reorder := poll(retry.Cursor)
	if reorder.Full == nil {
		t.Fatal("order")
	}
	if _, ok := q.jobReply(request{Op: "jobs"}).([]transferView); !ok || poll(reorder.Cursor).Full == nil {
		t.Fatal("legacy reset")
	}
}
