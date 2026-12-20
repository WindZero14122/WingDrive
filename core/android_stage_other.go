//go:build !android

package main

import (
	"context"
	"io/fs"
	"os"
)

func syncAndroidProofParent(string) error                               { return nil }
func androidProofPlatform() bool                                        { return false }
func (q *transferQueue) acceptAndroidStage(*transfer, fs.FileInfo) bool { return false }
func (q *transferQueue) androidStageDigest(context.Context, *transfer, *os.File, fs.FileInfo) (string, bool) {
	return "", false
}

func (q *transferQueue) preflightAndroidStages(context.Context, []transferSpec) error { return nil }
