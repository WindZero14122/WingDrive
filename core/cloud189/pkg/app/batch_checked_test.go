package app

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gowsp/cloud189/internal/invoker"
	"github.com/gowsp/cloud189/pkg/drive"
)

type checkedBatchFixture struct {
	drive.Backend
	batch batchTaskClient
}

func (b checkedBatchFixture) Root() drive.Entry { return personalRoot }
func (b checkedBatchFixture) Stat(_ context.Context, name string) (drive.Entry, error) {
	if name != "destination" {
		return nil, fs.ErrNotExist
	}
	return &systemFolder{id: "target", name: "destination"}, nil
}
func (b checkedBatchFixture) List(_ context.Context, d drive.Entry, _ drive.FileType) ([]drive.Entry, error) {
	if d.ID() == personalRoot.ID() {
		return []drive.Entry{&systemFolder{id: "source-id", name: "source"}}, nil
	}
	return nil, nil
}
func (b checkedBatchFixture) CopyWithOptions(ctx context.Context, target drive.Entry, _ drive.ConflictPolicy, items ...drive.Entry) error {
	return b.batch.run(ctx, "COPY", targetID(target), items...)
}
func (b checkedBatchFixture) MoveWithOptions(ctx context.Context, target drive.Entry, _ drive.ConflictPolicy, items ...drive.Entry) error {
	return b.batch.run(ctx, "MOVE", targetID(target), items...)
}

func TestCheckedBatchNeverReplaysAnAmbiguousMutation(t *testing.T) {
	for _, tc := range []struct {
		name, operation string
		scope           invoker.Scope
		status          int
	}{
		{"personal-copy", "copy", invoker.PersonalScope, 400},
		{"personal-move", "move", invoker.PersonalScope, 403},
		{"family-copy", "copy", invoker.FamilyScope, 307},
		{"family-move", "move", invoker.FamilyScope, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts, refresh, other atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/batch/createBatchTask.action" || r.Method != http.MethodPost {
					other.Add(1)
					return
				}
				posts.Add(1)
				if tc.status == 307 {
					w.Header().Set("Location", "/unexpected")
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, "private synthetic undecodable response")
			}))
			defer srv.Close()
			iv := invoker.NewInvoker(srv.URL, func(context.Context) error { refresh.Add(1); return nil }, &invoker.Config{})
			iv.SetPrepareE(func(r *http.Request) error {
				if invoker.RequestScope(r) != tc.scope {
					return errors.New("wrong scope")
				}
				return nil
			})
			d := drive.New(checkedBatchFixture{batch: batchTaskClient{invoker: iv, scope: tc.scope}})
			err := d.ApplyCheckedTransfer(context.Background(), tc.operation, ".", drive.Selection{Name: "source", ID: "source-id"}, d, "destination", "target")
			if err != drive.ErrTransferUncertain || posts.Load() != 1 || refresh.Load() != 0 || other.Load() != 0 {
				t.Fatalf("unexpected result: error=%v posts=%d refresh=%d other=%d", err, posts.Load(), refresh.Load(), other.Load())
			}
		})
	}
}
func TestCheckedBatchCanRetryStatusButDoesNotResolveCollision(t *testing.T) {
	var created, polled, refreshed, unexpected atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/batch/createBatchTask.action":
			created.Add(1)
			_, _ = io.WriteString(w, `{"taskId":"fixture-task"}`)
		case "/batch/checkBatchTask.action":
			if polled.Add(1) == 1 {
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, `{"errorCode":"InvalidSessionKey","errorMsg":"expired"}`)
				return
			}
			_, _ = io.WriteString(w, `{"taskStatus":2}`)
		default:
			unexpected.Add(1)
		}
	}))
	defer srv.Close()
	iv := invoker.NewInvoker(srv.URL, func(context.Context) error { refreshed.Add(1); return nil }, &invoker.Config{})
	d := drive.New(checkedBatchFixture{batch: batchTaskClient{invoker: iv, scope: invoker.FamilyScope}})
	err := d.ApplyCheckedTransfer(context.Background(), "copy", ".", drive.Selection{Name: "source", ID: "source-id"}, d, "destination", "target")
	if err != fs.ErrExist || created.Load() != 1 || polled.Load() != 2 || refreshed.Load() != 1 || unexpected.Load() != 0 {
		t.Fatalf("error=%v create=%d poll=%d refresh=%d other=%d", err, created.Load(), polled.Load(), refreshed.Load(), unexpected.Load())
	}
}
