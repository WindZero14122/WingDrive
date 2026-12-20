package main

import (
	"crypto/rand"
	"encoding/hex"
	"io/fs"
	"path/filepath"
	"strings"
)

const maxAndroidCompletionProofs = 512

func isAndroidCompletionRPC(op string) bool {
	return op == "androidUploadCompletionProof" || op == "androidUploadCompletionAck"
}

type androidCompletionMatch struct {
	Account, Key, Family, Path, Local, StagedIdentity, ContentSha256 string
	Size                                                             int64
}
type androidCompletionRecord struct {
	androidCompletionMatch
	ProofID, Parent, Leaf, RemoteID, ReceiptMD5 string
	Acknowledged                                bool `json:",omitempty"`
}

func lowerHexToken(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func (m androidCompletionMatch) valid(owner string) bool {
	return lowerHexToken(owner, 32) && m.Account == owner && lowerHexToken(m.Key, 32) && lowerHexToken(m.StagedIdentity, 64) && lowerHexToken(m.ContentSha256, 64) && m.Size >= 0 && len(m.Path) <= 4096 && fs.ValidPath(m.Path) && !strings.ContainsAny(m.Path, "\\\x00") && len(m.Family) <= 256 && (m.Family == "" || validReceiptParent(m.Family)) && len(m.Local) <= 4096 && filepath.IsAbs(m.Local) && filepath.Clean(m.Local) == m.Local
}
func (p androidCompletionRecord) valid(owner string) bool {
	return p.androidCompletionMatch.valid(owner) && lowerHexToken(p.ProofID, 32) && validReceiptParent(p.Parent) && validReceiptParent(p.RemoteID) && validLeaf(p.Leaf) && lowerHexToken(p.ReceiptMD5, 32)
}
func validAndroidCompletionLedger(owner string, rows []androidCompletionRecord) bool {
	if len(rows) > maxAndroidCompletionProofs {
		return false
	}
	keys := map[string]bool{}
	for _, p := range rows {
		if !p.valid(owner) || keys[p.Key] {
			return false
		}
		keys[p.Key] = true
	}
	return true
}

// Requires a successful pinned provider receipt.
func (q *transferQueue) retainAndroidCompletion(t *transfer, remoteID string) {
	if !q.androidProofs || !t.Upload || t.Dir || t.BulkID != "" || t.BackupID != "" || t.TwoWay || !t.ReceiptPending || t.StagedMD5 == "" || !strings.EqualFold(t.StagedMD5, t.Checkpoint.MD5) {
		return
	}
	p := androidCompletionRecord{androidCompletionMatch: androidCompletionMatch{q.owner, t.Key, t.Family, t.Path, t.Local, t.StagedIdentity, t.StagedContentSha256, t.Size}, Parent: t.ReceiptParent, Leaf: t.targetName(), RemoteID: remoteID, ReceiptMD5: strings.ToLower(t.Checkpoint.MD5)}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return
	}
	p.ProofID = hex.EncodeToString(b[:])
	if !p.valid(q.owner) {
		return
	}
	for _, row := range q.androidCompletions {
		if row.Key == p.Key {
			return
		}
	}
	if len(q.androidCompletions) == maxAndroidCompletionProofs {
		i := -1
		for j, row := range q.androidCompletions {
			if row.Acknowledged {
				i = j
				break
			}
		}
		if i < 0 {
			return
		}
		copy(q.androidCompletions[i:], q.androidCompletions[i+1:])
		q.androidCompletions = q.androidCompletions[:len(q.androidCompletions)-1]
	}
	q.androidCompletions = append(q.androidCompletions, p)
}
func (q *transferQueue) androidStageReserved(items []*transfer, spec transferSpec) bool {
	// A private staging slot is one-shot. Never release it while a second
	// ordinary queue row could still rely on the same source copy.
	for _, t := range items {
		if (t.StagedIdentity != "" || spec.StagedIdentity != "") &&
			(t.Local == spec.Local || spec.StagedIdentity != "" && t.StagedIdentity == spec.StagedIdentity) {
			return true
		}
	}
	for _, p := range q.androidCompletions {
		if p.Local == spec.Local || spec.StagedIdentity != "" && p.StagedIdentity == spec.StagedIdentity {
			return true
		}
	}
	return false
}
func (q *transferQueue) androidCompletionRPC(r request, persist func() error) (any, error) {
	if !q.androidProofs {
		return nil, fs.ErrInvalid
	}
	ack := r.Op == "androidUploadCompletionAck"
	no := map[string]bool{"verified": false}
	if ack {
		no = map[string]bool{"acknowledged": false}
	}
	match := androidCompletionMatch{Account: r.Account, Key: r.Key, Family: r.Family, Path: r.Path, Local: r.Local, StagedIdentity: r.StagedIdentity, ContentSha256: r.ContentSha256, Size: r.Size}
	if !match.valid(q.owner) || (ack && !lowerHexToken(r.ProofID, 32)) {
		return no, nil
	}
	for i, p := range q.androidCompletions {
		if p.androidCompletionMatch != match {
			continue
		}
		if q.dirty {
			return nil, errQueue
		}
		if !ack {
			if p.Acknowledged {
				return no, nil
			}
			if err := syncAndroidProofParent(q.file); err != nil {
				return nil, errQueue
			}
			return map[string]any{"verified": true, "proofId": p.ProofID, "contentSha256": p.ContentSha256}, nil
		}
		if p.ProofID != r.ProofID {
			return no, nil
		}
		if err := ackAndroidProof(q, i, persist); err != nil {
			return nil, err
		}
		return map[string]bool{"acknowledged": true}, nil
	}
	return no, nil
}
func ackAndroidProof(q *transferQueue, i int, persist func() error) error {
	if q.androidCompletions[i].Acknowledged {
		return nil
	}
	q.androidCompletions[i].Acknowledged = true
	if err := persist(); err != nil {
		q.androidCompletions[i].Acknowledged = false
		return err
	}
	return nil
}
