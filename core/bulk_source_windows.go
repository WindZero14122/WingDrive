package main

import (
	"context"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

const maxSourceExamples = 20

type bulkSourcePreview struct {
	PreviewIdentity                 string
	Included, Excluded, Unsupported int
	Examples                        []string
}

// Keep the v1 policy fixed for existing persisted manifests. A later ruleset
// requires a new policy version rather than silently changing resumed scans.
func sourceExcluded(name, local string, isDir, isLink bool) bool {
	switch strings.ToLower(name) {
	case ".git":
		return true // Also a worktree pointer file.
	case "node_modules", ".dart_tool", ".gradle", ".cache", "__pycache__", "build", "dist":
		if isDir || isLink {
			return true
		}
		// Some Windows providers classify reparse points as irregular files.
		p, err := syscall.UTF16PtrFromString(local)
		if err != nil {
			return false
		}
		attr, err := syscall.GetFileAttributes(p)
		return err == nil && attr&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
	}
	return false
}

func previewBulkSource(ctx context.Context, local string) (any, error) {
	if !filepath.IsAbs(local) {
		return nil, fs.ErrInvalid
	}
	local = filepath.Clean(local)
	if local == filepath.Dir(local) || !safeComponent(filepath.Base(local)) {
		return nil, errUnsafeTree
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	identity, err := backupIdentity(local)
	if err != nil {
		return nil, err
	}
	res := bulkSourcePreview{Examples: []string{}, PreviewIdentity: identity}
	err = scanBulkTreeWithExclusions(bulkGroup{Local: local, Path: ".", Identity: identity, SourcePolicy: bulkSourceV1}, func(row *transfer) error {
		if row.State == "failed" {
			res.Unsupported++
		} else {
			res.Included++
		}
		if res.Included+res.Unsupported > maxBulkFiles {
			return errBulkLimit
		}
		return nil
	}, ctx.Err, func(rel string) {
		res.Excluded++
		if len(res.Examples) < maxSourceExamples {
			res.Examples = append(res.Examples, rel)
		}
	})
	if err != nil {
		return nil, err
	}
	if latest, err := backupIdentity(local); err != nil || latest != identity {
		return nil, errBulkSourcePreviewStale
	}
	slices.Sort(res.Examples)
	return res, nil
}
