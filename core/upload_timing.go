package main

import (
	"context"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/gowsp/cloud189/pkg/drive"
)

type uploadStageSummary struct {
	Samples     uint64
	TotalMicros uint64
	MaxMicros   uint64
}

var uploadTimings = struct {
	sync.Mutex
	stages map[drive.UploadStage]uploadStageSummary
}{stages: make(map[drive.UploadStage]uploadStageSummary)}

func uploadTimingEnabled() bool {
	return runtime.GOOS == "windows" && os.Getenv("WINGDRIVE_UPLOAD_TIMING") == "1"
}

func familyUploadTiming(ctx context.Context, t *transfer) context.Context {
	if !uploadTimingEnabled() || t.BulkID == "" || t.Family == "" || !t.Upload || t.Dir {
		return ctx
	}
	return drive.WithUploadTiming(ctx, observeUploadStage)
}
func observeUploadStage(stage drive.UploadStage, d time.Duration) {
	switch stage {
	case drive.UploadChecks, drive.UploadPrepare, drive.UploadHash, drive.UploadInit, drive.UploadTarget, drive.UploadPayload, drive.UploadCommit, drive.UploadReceipt:
	default:
		return
	}
	n := uint64(d.Microseconds())
	uploadTimings.Lock()
	defer uploadTimings.Unlock()
	v := uploadTimings.stages[stage]
	v.Samples++
	v.TotalMicros += n
	v.MaxMicros = max(v.MaxMicros, n)
	uploadTimings.stages[stage] = v
}

func currentUploadTimings() map[drive.UploadStage]uploadStageSummary {
	uploadTimings.Lock()
	defer uploadTimings.Unlock()
	out := make(map[drive.UploadStage]uploadStageSummary, len(uploadTimings.stages))
	if uploadTimingEnabled() {
		for k, v := range uploadTimings.stages {
			out[k] = v
		}
	}
	return out
}
