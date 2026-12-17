package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gowsp/cloud189/pkg/drive"
)

const maxJobs = 5000

var errFull = errors.New("queue full")
var errUnsafeTree = errors.New("unsafe directory entry")

type folderSource interface {
	StatContext(context.Context, string) (drive.Entry, error)
	ReadDirContext(context.Context, string) ([]fs.DirEntry, error)
}

// Plan before mutating the queue. A leaf represents a file or an empty directory.
type folderPlan struct {
	digests   map[string]string
	tasks     []transferSpec
	remaining int
}

func (p *folderPlan) add(t transferSpec) error {
	if len(p.tasks) >= p.remaining {
		return errFull
	}
	p.tasks = append(p.tasks, t)
	return nil
}

func (s *session) expand(ctx context.Context, tasks []transferSpec, capacity int) ([]transferSpec, error) {
	p := folderPlan{remaining: capacity}
	for _, t := range tasks {
		if !filepath.IsAbs(t.Local) || !fs.ValidPath(t.Path) || strings.ContainsAny(t.Path, "\\\x00") {
			return nil, fs.ErrInvalid
		}
		t.Local = filepath.Clean(t.Local)
		t.Base, t.Root = "", ""
		if t.Upload {
			info, err := os.Lstat(t.Local)
			if err != nil {
				return nil, err
			}
			if !info.IsDir() && !info.Mode().IsRegular() || t.Dir && !info.IsDir() {
				return nil, errUnsafeTree
			}
			t.Dir = info.IsDir()
		}
		if !t.Dir {
			if err := p.add(t); err != nil {
				return nil, err
			}
			continue
		}
		t.Root = filepath.Dir(t.Local)
		if t.Root == t.Local || !safeComponent(filepath.Base(t.Local)) {
			return nil, errUnsafeTree
		}
		if t.Upload {
			t.Base = t.Path
			if err := p.upload(ctx, t, 0); err != nil {
				return nil, err
			}
		} else {
			if t.ID == "" || t.Path == "." {
				return nil, fs.ErrInvalid
			}
			d := s.client.Personal()
			if t.Family != "" {
				var err error
				d, err = s.client.Family(ctx, t.Family)
				if err != nil {
					return nil, err
				}
			}
			if err := p.download(ctx, d, t, 0); err != nil {
				return nil, err
			}
		}
	}
	return p.tasks, nil
}

func safeComponent(name string) bool {
	return validLeaf(name) && filepath.IsLocal(name) && !strings.ContainsAny(name, `<>:"|?*`) && !strings.HasSuffix(name, ".") && !strings.HasSuffix(name, " ") && strings.IndexFunc(name, func(c rune) bool { return c < 32 }) < 0
}

func (p *folderPlan) upload(ctx context.Context, t transferSpec, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if depth > 128 {
		return errUnsafeTree
	}
	entries, err := os.ReadDir(t.Local)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return p.add(t)
	}
	for _, e := range entries {
		if !safeComponent(e.Name()) || (!e.IsDir() && !e.Type().IsRegular()) {
			return errUnsafeTree
		}
		child := t
		child.Path = path.Join(t.Path, filepath.Base(t.Local))
		child.Local = filepath.Join(t.Local, e.Name())
		child.Dir = e.IsDir()
		if child.Dir {
			err = p.upload(ctx, child, depth+1)
		} else {
			err = p.add(child)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *folderPlan) download(ctx context.Context, d folderSource, t transferSpec, depth int) error {
	if depth > 128 {
		return errUnsafeTree
	}
	dir, err := d.StatContext(ctx, t.Path)
	if err != nil {
		return err
	}
	if !dir.IsDir() || dir.ID() != t.ID {
		return drive.ErrChanged
	}
	entries, err := d.ReadDirContext(ctx, t.Path)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		t.Size = 0
		return p.add(t)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		obj, ok := e.(drive.Entry)
		key := strings.ToUpper(e.Name())
		if !ok || obj.ID() == "" || !safeComponent(e.Name()) || seen[key] {
			return errUnsafeTree
		}
		seen[key] = true
		child := t
		child.Path = path.Join(t.Path, e.Name())
		child.Local = filepath.Join(t.Local, e.Name())
		child.Dir, child.ID, child.Size = e.IsDir(), obj.ID(), obj.Size()
		if child.Dir {
			err = p.download(ctx, d, child, depth+1)
		} else {
			if p.digests != nil {
				p.digests[child.Local] = strings.ToLower(contentMD5(obj))
			}
			err = p.add(child)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Refuse junctions or symlinks in the selected tree, including on restart.
func localParents(t *transfer, create bool) error {
	if t.Root == "" {
		return nil
	}
	dir := filepath.Dir(t.Local)
	if t.Dir {
		dir = t.Local
	}
	rel, err := filepath.Rel(t.Root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return errUnsafeTree
	}
	cur := t.Root
	for _, name := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, name)
		info, err := os.Lstat(cur)
		if create && errors.Is(err, fs.ErrNotExist) {
			if err = os.Mkdir(cur, 0755); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			info, err = os.Lstat(cur)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errUnsafeTree
		}
	}
	return nil
}

type folderPreparer interface {
	StatContext(context.Context, string) (drive.Entry, error)
	Mkdir(context.Context, string, fs.FileMode) error
}

func (q *transferQueue) prepareFolder(ctx context.Context, d folderPreparer, t *transfer) error {
	if t.Root == "" {
		return nil
	}
	if !t.Upload {
		if t.Dir {
			e, err := d.StatContext(ctx, t.Path)
			if err != nil {
				return err
			}
			if !e.IsDir() || e.ID() != t.ID {
				return drive.ErrChanged
			}
			return localParents(t, true)
		}
		return nil
	}
	if err := localParents(t, false); err != nil {
		return localUploadError(err)
	}
	target := t.Path
	if t.Dir {
		target = path.Join(target, filepath.Base(t.Local))
	}
	// A family's remote directory lookup can paginate at every path level.
	// Let existing paths resolve independently. A miss is not proof after
	// taking the creation lock: a sibling may have created the folder.
	if t.Family != "" {
		if err := checkUploadFolder(ctx, d, target); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	q.mkdir.Lock()
	defer q.mkdir.Unlock()
	if err := checkUploadFolder(ctx, d, target); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	base, err := d.StatContext(ctx, t.Base)
	if err != nil {
		return err
	}
	if !base.IsDir() {
		return drive.ErrChanged
	}
	return d.Mkdir(ctx, target, 0755)
}

func checkUploadFolder(ctx context.Context, d folderPreparer, target string) error {
	entry, err := d.StatContext(ctx, target)
	if err != nil {
		return err
	}
	if !entry.IsDir() {
		return fs.ErrExist
	}
	return nil
}
