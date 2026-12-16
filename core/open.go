package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func (q *transferQueue) localTarget(key string, reveal bool) (string, error) {
	q.mu.Lock()
	var job *transfer
	for _, t := range q.items {
		if t.Key == key && t.State == "done" && !t.Upload {
			job = t
			break
		}
	}
	q.mu.Unlock()
	if job == nil || !filepath.IsAbs(job.Local) || !safeComponent(filepath.Base(job.Local)) {
		return "", fs.ErrPermission
	}
	if err := localParents(job, false); err != nil {
		return "", err
	}
	info, err := os.Lstat(job.Local)
	if err != nil {
		return "", err
	}
	if info.IsDir() != job.Dir || (!job.Dir && !info.Mode().IsRegular()) {
		return "", fs.ErrPermission
	}
	if reveal {
		return job.Local, nil
	}
	if !job.canOpen() || info.Size() != job.Size {
		return "", fs.ErrPermission
	}
	return job.Local, nil
}

func (t transferView) canOpen() bool {
	if t.Dir || t.Upload || t.State != "done" {
		return false
	}
	switch strings.ToLower(filepath.Ext(t.Local)) {
	case ".txt", ".md", ".markdown", ".pdf", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".mp3", ".wav", ".mp4", ".mkv", ".flac", ".mov", ".webm", ".docx", ".xlsx", ".pptx":
		return true
	}
	return false
}
