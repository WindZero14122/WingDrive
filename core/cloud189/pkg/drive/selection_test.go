package drive

import (
	"context"
	"errors"
	"io/fs"
	"testing"
)

func TestSelection(t *testing.T) {
	b := newMemoryBackend()
	d := New(b)
	ctx := context.Background()
	file := Selection{"hello.txt", "hello"}
	folder := Selection{"dir", "dir"}
	for _, c := range []struct {
		op, target string
		items      []Selection
		want       error
	}{
		{"delete", "", []Selection{folder, {"hello.txt", "old"}}, ErrChanged},
		{"delete", "", []Selection{file, file}, ErrChanged},
		{"rename", "dir", []Selection{file}, fs.ErrExist},
		{"rename", "../escape", []Selection{file}, fs.ErrInvalid},
		{"copy", "dir/sub", []Selection{folder}, fs.ErrInvalid},
		{"move", ".", []Selection{file}, fs.ErrInvalid},
	} {
		if err := d.ApplySelection(ctx, c.op, ".", c.items, d, c.target); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.op, err)
		}
	}
	if b.removeCalls != 0 {
		t.Fatal("invalid batch reached backend")
	}
	if err := d.ApplySelection(ctx, "delete", ".", []Selection{file, folder}, d, ""); err != nil || b.removed != 2 || b.removeCalls != 1 {
		t.Fatal("batch delete", err)
	}
}
