package main

import (
	"context"
	"github.com/gowsp/cloud189/pkg/drive"
	"testing"
)

func TestFamilyBulkTimingOptIn(t *testing.T) {
	s := &session{}
	ctx := context.Background()
	task := &transfer{BulkID: "synthetic", transferView: transferView{transferSpec: transferSpec{Family: "synthetic", Upload: true}}}
	t.Setenv("WINGDRIVE_UPLOAD_TIMING", "")
	drive.TimeUploadStage(familyUploadTiming(ctx, task), drive.UploadCommit)()
	result, err := s.run(ctx, request{Op: "uploadTiming"})
	if err != nil || len(result.(map[drive.UploadStage]uploadStageSummary)) != 0 {
		t.Fatalf("disabled: %v %v", result, err)
	}
	t.Setenv("WINGDRIVE_UPLOAD_TIMING", "1")
	initial := currentUploadTimings()[drive.UploadCommit].Samples
	drive.TimeUploadStage(familyUploadTiming(ctx, &transfer{transferView: transferView{transferSpec: transferSpec{Family: "synthetic", Upload: true}}}), drive.UploadCommit)()
	drive.TimeUploadStage(familyUploadTiming(ctx, task), drive.UploadCommit)()
	result, err = s.run(ctx, request{Op: "uploadTiming"})
	if err != nil || result.(map[drive.UploadStage]uploadStageSummary)[drive.UploadCommit].Samples != initial+1 {
		t.Fatalf("enabled: %v %v", result, err)
	}
}
