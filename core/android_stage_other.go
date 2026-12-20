//go:build !android

package main

import (
	"context"
	"io/fs"
	"os"
)

func syncAndroidProofParent(string) error                               { return nil }
func androidProofPlatform() bool                                        { return false }
func (q *transferQueue) verifyAndroidStage(*transfer, fs.FileInfo) bool { return false }
func (q *transferQueue) androidStageDigest(context.Context, *transfer, *os.File, fs.FileInfo) (string, bool) {
	return "", false
}
