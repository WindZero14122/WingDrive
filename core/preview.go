package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/gowsp/cloud189/pkg/drive"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"unicode/utf8"
)

var errPreview = errors.New("unsupported preview")

func (s *session) preview(ctx context.Context, d *drive.FS, r request) (any, error) {
	f, err := d.OpenContext(ctx, r.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	e, ok := info.(drive.Entry)
	if !ok || e.IsDir() || r.ID == "" || r.ID != e.ID() {
		return nil, drive.ErrChanged
	}
	if r.Op == "text" {
		return textPreview(f)
	}
	limit := int64(32 << 20)
	var cache string
	if r.Op == "thumb" {
		limit = 6 << 20
		key := sha256.Sum256([]byte(fmt.Sprintf("%x:%s:%s:%d:%d:%s", sha256.Sum256(s.store.previous), r.Family, r.ID, e.Size(), e.ModTime().UnixNano(), r.Path)))
		if s.store.file != "" {
			cache = filepath.Join(filepath.Dir(s.store.file), "thumbs", fmt.Sprintf("%x.dpapi", key))
		}
		if raw, err := os.ReadFile(cache); err == nil {
			if data, err := cryptSession(raw, false); err == nil {
				return data, nil
			}
		}
	}
	if e.Size() <= 0 || e.Size() > limit {
		return nil, errPreview
	}
	data, err := io.ReadAll(io.LimitReader(f, e.Size()+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != e.Size() {
		return nil, io.ErrUnexpectedEOF
	}
	if r.Op == "pdf" {
		if !bytes.HasPrefix(data, []byte("%PDF-")) {
			return nil, errPreview
		}
		return data, nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 40000000/cfg.Height {
		return nil, errPreview
	}
	if r.Op == "image" {
		return data, nil
	}
	thumb, err := thumbnail(data)
	if err != nil {
		return nil, errPreview
	}
	if cache != "" {
		storeThumb(cache, thumb)
	}
	return thumb, nil
}

func textPreview(r io.Reader) (any, error) {
	const maxBytes = 256 << 10
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	truncated := len(data) > maxBytes
	if truncated {
		data = data[:maxBytes]
		for n := 0; n < 3 && !utf8.Valid(data); n++ {
			data = data[:len(data)-1]
		}
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, errPreview
	}
	return map[string]any{"text": string(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})), "truncated": truncated}, nil
}

func thumbnail(data []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	scale := max(w, h, 192)
	dst := image.NewNRGBA(image.Rect(0, 0, max(1, w*192/scale), max(1, h*192/scale)))
	for y := 0; y < dst.Rect.Dy(); y++ {
		for x := 0; x < dst.Rect.Dx(); x++ {
			dst.Set(x, y, src.At(b.Min.X+x*w/dst.Rect.Dx(), b.Min.Y+y*h/dst.Rect.Dy()))
		}
	}
	var buf bytes.Buffer
	err = png.Encode(&buf, dst)
	return buf.Bytes(), err
}

func storeThumb(file string, data []byte) {
	dir := filepath.Dir(file)
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	raw, err := cryptSession(data, true)
	if err != nil || os.WriteFile(file, raw, 0600) != nil {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= 256 {
		return
	}
	var files []os.FileInfo
	for _, entry := range entries {
		if !entry.Type().IsRegular() || len(entry.Name()) != 70 || filepath.Ext(entry.Name()) != ".dpapi" {
			continue
		}
		if info, err := entry.Info(); err == nil {
			files = append(files, info)
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ModTime().Before(files[j].ModTime()) })
	for len(files) > 240 {
		os.Remove(filepath.Join(dir, files[0].Name()))
		files = files[1:]
	}
}
