package drive

import (
	"context"
	"errors"
	"io/fs"
	"testing"
)

type transferFixture struct {
	*memoryBackend
	targetID string
	calls    int
}

func (b *transferFixture) CopyWithOptions(_ context.Context, target Entry, policy ConflictPolicy, sources ...Entry) error {
	if policy != ConflictError || len(sources) != 1 {
		return fs.ErrInvalid
	}
	b.targetID, b.calls = target.ID(), b.calls+1
	return nil
}

func TestApplyCheckedTransferKeepsExpectedDirectoryAndRejectsCollisions(t *testing.T) {
	b := &transferFixture{memoryBackend: newMemoryBackend()}
	d := New(b)
	ctx := context.Background()
	file := Selection{"hello.txt", "hello"}
	if err := d.ApplyCheckedTransfer(ctx, "copy", ".", file, d, "dir", "replaced"); !errors.Is(err, ErrChanged) || b.calls != 0 {
		t.Fatalf("stale %v %d", err, b.calls)
	}
	b.files["dir/HELLO.TXT"] = &memoryFile{id: "other", parent: "dir", name: "HELLO.TXT"}
	if err := d.ApplyCheckedTransfer(ctx, "copy", ".", file, d, "dir", "dir"); !errors.Is(err, fs.ErrExist) || b.calls != 0 {
		t.Fatalf("collision %v %d", err, b.calls)
	}
	delete(b.files, "dir/HELLO.TXT")
	if err := d.ApplyCheckedTransfer(ctx, "copy", ".", Selection{"hello.txt", "stale"}, d, "dir", "dir"); !errors.Is(err, ErrChanged) || b.calls != 0 {
		t.Fatalf("stale source %v %d", err, b.calls)
	}
	if err := d.ApplyCheckedTransfer(ctx, "copy", ".", file, d, "dir", "dir"); err != nil || b.calls != 1 || b.targetID != "dir" {
		t.Fatalf("safe copy %v %d %s", err, b.calls, b.targetID)
	}
}
