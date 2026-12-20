//go:build windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gowsp/cloud189/pkg/app"
	"github.com/gowsp/cloud189/pkg/drive"
)

func terminalFixture(dir string) (*transferQueue, *transfer, request) {
	ctx, stop := context.WithCancel(context.Background())
	stop()
	owner, key, identity, sha, digest := strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 64), strings.Repeat("d", 64), strings.Repeat("e", 32)
	local := filepath.Join(dir, "fixture.txt")
	q := &transferQueue{file: filepath.Join(dir, "queue"), ctx: ctx, owner: owner, androidProofs: true}
	item := &transfer{transferView: transferView{transferSpec: transferSpec{Upload: true, Path: ".", Local: local, Size: 8, StagedIdentity: identity, StagedContentSha256: sha}, Key: key, State: "failed", Done: 8}, ReceiptPending: true, ReceiptParent: ".", Checkpoint: app.UploadCheckpoint{MD5: digest}, StagedMD5: digest}
	q.items = []*transfer{item}
	return q, item, request{Op: "androidUploadCompletionProof", Account: owner, Key: key, Path: ".", Local: local, Size: 8, StagedIdentity: identity, ContentSha256: sha}
}

func assertNoTerminalProof(t *testing.T, q *transferQueue, r request) {
	t.Helper()
	result, err := q.androidCompletionRPC(r, func() error { t.Fatal("unexpected write"); return errQueue })
	got, ok := result.(map[string]bool)
	if err != nil || !ok || got["verified"] || got["acknowledged"] {
		t.Fatalf("nonpositive expected: %T %v", result, err)
	}
}
func TestAndroidCompletionRequiresAuthoritativeReceipt(t *testing.T) {
	for _, mutation := range []string{"missing", "changed-parent", "wrong-digest", "legacy", "verified"} {
		t.Run(mutation, func(t *testing.T) {
			q, item, r := terminalFixture(t.TempDir())
			assertNoTerminalProof(t, q, r)
			// Initialize the Windows fixture DB without Android-only fields before
			// exercising the shared transfer clear/discard logic.
			if err := q.save(); err != nil {
				t.Fatal(err)
			}
			backend := &receiptFixture{visible: receiptEntry{name: "fixture.txt", size: 8, digest: item.StagedMD5}}
			switch mutation {
			case "missing":
				backend.visible = nil
			case "changed-parent":
				item.ReceiptParent = "other-folder"
			case "wrong-digest":
				backend.visible = receiptEntry{name: "fixture.txt", size: 8, digest: strings.Repeat("f", 32)}
			case "legacy":
				item.StagedMD5 = ""
			}
			run, cancel := context.WithCancel(context.Background())
			item.cancel = cancel
			q.workDrive(run, drive.New(backend), item, nil)
			if backend.writes != 0 {
				t.Fatalf("receipt recovery wrote upstream")
			}
			if mutation != "verified" {
				assertNoTerminalProof(t, q, r)
				return
			}
			if item.State != "done" || len(q.androidCompletions) != 1 {
				t.Fatal("verified receipt not retained")
			}
			for _, op := range []string{"clearDone", "discard"} {
				q.items = []*transfer{item}
				if err := q.command(request{Op: op, ID: item.Key}); err != nil {
					t.Fatal(err)
				}
				if len(q.items) != 0 || len(q.androidCompletions) != 1 {
					t.Fatal("transfer clearing removed completion")
				}
			}
			raw, err := json.Marshal(queueSnapshot{AndroidCompletions: q.androidCompletions})
			var reloaded queueSnapshot
			if err != nil || json.Unmarshal(raw, &reloaded) != nil || !validAndroidCompletionLedger(q.owner, reloaded.AndroidCompletions) || len(reloaded.AndroidCompletions) != 1 {
				t.Fatal("encrypted snapshot plaintext schema round trip failed")
			}
			q.androidCompletions = reloaded.AndroidCompletions
			proof, err := q.androidCompletionRPC(r, nil)
			if err != nil || proof.(map[string]any)["contentSha256"] != r.ContentSha256 {
				t.Fatal("exact completion proof lost")
			}
		})
	}
}
func TestAndroidCompletionProofExactBindingAndAck(t *testing.T) {
	q, item, r := terminalFixture(t.TempDir())
	q.retainAndroidCompletion(item, "remote-id")
	if len(q.androidCompletions) != 1 {
		t.Fatal("missing completion")
	}
	for _, mutate := range []func(*request){
		func(r *request) { r.Account = strings.Repeat("3", 32) }, func(r *request) { r.Key = strings.Repeat("3", 32) },
		func(r *request) { r.Family = "family-two" }, func(r *request) { r.Path = "other" }, func(r *request) { r.Local = filepath.Join(filepath.Dir(r.Local), "other") }, func(r *request) { r.Size++ },
		func(r *request) { r.StagedIdentity = strings.Repeat("3", 64) }, func(r *request) { r.ContentSha256 = strings.Repeat("3", 64) },
	} {
		wrong := r
		mutate(&wrong)
		assertNoTerminalProof(t, q, wrong)
	}
	q.owner = strings.Repeat("7", 32)
	assertNoTerminalProof(t, q, r)
	q.owner = r.Account
	q.dirty = true
	if _, err := q.androidCompletionRPC(r, nil); !errors.Is(err, errQueue) {
		t.Fatal("unpersisted proof exposed")
	}
	q.dirty = false
	ack := r
	ack.Op = "androidUploadCompletionAck"
	ack.ProofID = strings.Repeat("3", 32)
	assertNoTerminalProof(t, q, ack)
	ack.ProofID = q.androidCompletions[0].ProofID
	if _, err := q.androidCompletionRPC(ack, func() error { return errQueue }); !errors.Is(err, errQueue) || q.androidCompletions[0].Acknowledged {
		t.Fatal("failed durable acknowledgement leaked")
	}
	calls := 0
	for i := 0; i < 2; i++ {
		res, err := q.androidCompletionRPC(ack, func() error { calls++; return nil })
		if err != nil || res.(map[string]bool)["acknowledged"] != true {
			t.Fatal("exact ack failed")
		}
	}
	if calls != 1 {
		t.Fatal("ack not idempotent")
	}
	assertNoTerminalProof(t, q, r)
	q.androidProofs = false
	if _, err := q.androidCompletionRPC(r, nil); !errors.Is(err, fs.ErrInvalid) {
		t.Fatal("Windows route unexpectedly enabled")
	}
}
func TestAndroidCompletionOneShotPrivateStage(t *testing.T) {
	q, item, r := terminalFixture(t.TempDir())
	spec := item.transferSpec
	spec.Path = "different"
	if !q.androidStageReserved(q.items, spec) {
		t.Fatal("different target reused slot")
	}
	spec.StagedIdentity = ""
	if !q.androidStageReserved(q.items, spec) {
		t.Fatal("legacy enqueue reused attested slot")
	}
	q.retainAndroidCompletion(item, "remote-id")
	q.items = nil
	if !q.androidStageReserved(q.items, spec) {
		t.Fatal("clearing terminal row unreserved retained stage")
	}
	raw, err := json.Marshal(r)
	var wire request
	if err != nil || json.Unmarshal(raw, &wire) != nil || wire.Account != r.Account || wire.Key != r.Key || wire.Local != r.Local || wire.Path != r.Path || wire.Size != r.Size || wire.ContentSha256 != r.ContentSha256 || wire.StagedIdentity != r.StagedIdentity {
		t.Fatal("completion wire tuple did not round trip")
	}
}
func TestAndroidCompletionCapacityDoesNotEvictUnacknowledged(t *testing.T) {
	q, item, _ := terminalFixture(t.TempDir())
	for i := 0; i < maxAndroidCompletionProofs; i++ {
		item.Key = fmt.Sprintf("%032x", i)
		q.retainAndroidCompletion(item, "remote-id")
	}
	before := q.androidCompletions[0].Key
	item.Key = strings.Repeat("a", 32)
	q.retainAndroidCompletion(item, "remote-id")
	if len(q.androidCompletions) != maxAndroidCompletionProofs || q.androidCompletions[0].Key != before {
		t.Fatal("capacity evicted outstanding proof")
	}
	q.androidCompletions[0].Acknowledged = true
	q.retainAndroidCompletion(item, "remote-id")
	if len(q.androidCompletions) != maxAndroidCompletionProofs || q.androidCompletions[0].Key == before || q.androidCompletions[len(q.androidCompletions)-1].Key != item.Key {
		t.Fatal("capacity failed to replace acknowledged record")
	}
}
