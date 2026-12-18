package drive

import (
	"context"
	"time"
)

// UploadStage names coarse intervals. No object or session identifiers are passed.
type UploadStage string

const (
	UploadChecks  UploadStage = "directory_checks"
	UploadPrepare UploadStage = "local_staging"
	UploadHash    UploadStage = "hash"
	UploadInit    UploadStage = "init"
	UploadTarget  UploadStage = "part_target"
	UploadPayload UploadStage = "payload"
	UploadCommit  UploadStage = "commit"
	UploadReceipt UploadStage = "receipt"
)

type uploadTimingKey struct{}

func WithUploadTiming(ctx context.Context, observe func(UploadStage, time.Duration)) context.Context {
	return context.WithValue(ctx, uploadTimingKey{}, observe)
}

// TimeUploadStage returns a finish callback; it is a no-op without a recorder.
func TimeUploadStage(ctx context.Context, stage UploadStage) func() {
	observe, _ := ctx.Value(uploadTimingKey{}).(func(UploadStage, time.Duration))
	if observe == nil {
		return func() {}
	}
	start := time.Now()
	return func() { observe(stage, time.Since(start)) }
}
