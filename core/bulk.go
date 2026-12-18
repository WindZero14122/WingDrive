package main

import (
	"errors"
	"io/fs"
	"strings"

	"github.com/gowsp/cloud189/pkg/drive"
)

var errBulkStorage = errors.New("bulk manifest storage unavailable")
var errBulkLimit = errors.New("bulk manifest limit")
var errBulkSourcePreviewStale = errors.New("bulk source preview stale")
var errBulkSourceMode = errors.New("bulk source mode conflict")
var errBulkUnverified = errors.New("bulk conflict target cannot be verified")

var errBulkReceipt = errors.New("bulk upload requires cloud receipt reconciliation")

type bulkRuntime interface {
	command(request) (any, error)
	canLeave(bool) error
	leave(bool) error
	pump()
	transferRunnable(string) bool
	verifySource(*transfer) error
	guardOrdinaryFolderUpload([]transferSpec) error
}

func visibleJobs(items []*transfer) []*transfer {
	hidden := false
	for _, t := range items {
		if t.BulkID != "" {
			hidden = true
			break
		}
	}
	if !hidden {
		return items
	}
	visible := make([]*transfer, 0, len(items))
	for _, t := range items {
		if t.BulkID == "" {
			visible = append(visible, t)
		}
	}
	return visible
}

type bulkObservation struct {
	ID, MD5        string
	Size, Modified int64
}

func observeBulk(info fs.FileInfo) *bulkObservation {
	entry, ok := info.(drive.Entry)
	if !ok || !entry.Mode().IsRegular() || entry.ID() == "" {
		return nil
	}
	digest := contentMD5(entry)
	if !validToken(digest) {
		return nil
	}
	return &bulkObservation{entry.ID(), digest, entry.Size(), entry.ModTime().UnixNano()}
}

func (seen *bulkObservation) matches(info fs.FileInfo) bool {
	if seen == nil {
		return false
	}
	current := observeBulk(info)
	return current != nil && seen.ID == current.ID && seen.Size == current.Size &&
		seen.Modified == current.Modified && strings.EqualFold(seen.MD5, current.MD5)
}

func bulkCommitMatches(t *transfer, entry drive.Entry) bool {
	return entry != nil && entry.Mode().IsRegular() && entry.Size() == t.Size &&
		len(t.BulkCommit) == 32 && strings.EqualFold(t.BulkCommit, contentMD5(entry))
}
