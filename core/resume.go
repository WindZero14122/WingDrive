package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"github.com/gowsp/cloud189/pkg/drive"
	"io"
	"io/fs"
	"os"
	"strings"
)

var errIntegrity = errors.New("content verification failed")

func (q *transferQueue) download(ctx context.Context, d *drive.FS, t *transfer) error {
	e, err := d.StatContext(ctx, t.Path)
	if err != nil {
		return err
	}
	if e.IsDir() || e.ID() != t.ID || e.Size() != t.Size {
		return drive.ErrChanged
	}
	if err := localParents(t, true); err != nil {
		return err
	}
	digest := contentMD5(e)
	if t.TwoWay {
		q.mu.Lock()
		t.SyncDigest = strings.ToLower(digest)
		q.mu.Unlock()
	}
	return resumeFile(ctx, t, digest, func(offset int64) (io.ReadCloser, error) {
		src, err := d.OpenRange(ctx, e, offset)
		if err != nil {
			return nil, err
		}
		return struct {
			io.Reader
			io.Closer
		}{q.downloadBodyReader(ctx, src), src}, nil
	}, func(n int64) { q.mu.Lock(); t.Done = n; q.mu.Unlock() })
}

func resumeFile(ctx context.Context, t *transfer, digest string, open func(int64) (io.ReadCloser, error), progress func(int64)) error {
	if err := t.checkTarget(os.Lstat(t.Local)); err != nil {
		return err
	}
	part := t.part()
	info, err := os.Lstat(part)
	flags := os.O_RDWR
	if errors.Is(err, fs.ErrNotExist) {
		flags |= os.O_CREATE | os.O_EXCL
	} else if err != nil {
		return err
	} else if !info.Mode().IsRegular() || info.Size() > t.Size {
		return errIntegrity
	}
	file, err := os.OpenFile(part, flags, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := md5.New()
	buffer := make([]byte, 128<<10)
	offset := int64(0)
	if info != nil {
		opened, err := file.Stat()
		if err != nil || !os.SameFile(info, opened) {
			return errIntegrity
		}
		if info.Size() > 0 && len(digest) != 32 {
			return errIntegrity
		}
		for offset < info.Size() {
			if err := ctx.Err(); err != nil {
				return err
			}
			n, err := file.Read(buffer)
			if err != nil {
				return err
			}
			hash.Write(buffer[:n])
			offset += int64(n)
		}
	}
	progress(offset)
	if offset < t.Size {
		body, err := open(offset)
		if err != nil {
			return err
		}
		defer body.Close()
		for offset < t.Size {
			if err := ctx.Err(); err != nil {
				return err
			}
			n, readErr := body.Read(buffer[:min(int64(len(buffer)), t.Size-offset)])
			if n > 0 {
				if _, err = file.Write(buffer[:n]); err != nil {
					return err
				}
				hash.Write(buffer[:n])
				offset += int64(n)
				progress(offset)
			}
			if readErr != nil {
				if readErr != io.EOF {
					return readErr
				}
				break
			}
		}
	}
	if offset != t.Size || digest != "" && !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), digest) {
		return errIntegrity
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := localParents(t, false); err != nil {
		return err
	}
	if err := t.checkTarget(os.Lstat(t.Local)); err != nil {
		return err
	}
	if t.replace != nil {
		return os.Rename(part, t.Local)
	}
	if err := publishDownload(part, t.Local); err != nil {
		return err
	}
	_ = os.Remove(part)
	return nil
}
