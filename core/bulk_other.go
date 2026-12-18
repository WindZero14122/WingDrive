//go:build !windows

package main

import (
	"context"
	"io/fs"
)

func openBulk(*transferQueue) (bulkRuntime, error) { return nil, nil }

func previewBulkSource(context.Context, string) (any, error) { return nil, fs.ErrPermission }
