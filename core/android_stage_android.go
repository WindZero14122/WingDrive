//go:build android

package main

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func androidProofPlatform() bool { return true }
func androidSlotID(id string) bool {
	if len(id) != 36 || id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' || id[14] != '4' || !strings.ContainsRune("89ab", rune(id[19])) {
		return false
	}
	return lowerHexToken(strings.ReplaceAll(id, "-", ""), 32)
}

func androidStageIdentityPrecision(info fs.FileInfo, expected string) (matched, javaMicros bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || st.Nlink != 1 {
		return false, false
	}
	fingerprint := func(nanos int64) string {
		value := fmt.Sprintf("WDS1\n%d\n%d\n%d\n%d\n%d\n%d\n", st.Dev, st.Ino, st.Size, st.Mtim.Sec, nanos, st.Ctim.Sec)
		return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
	}
	nanos := int64(st.Mtim.Nsec)
	if fingerprint(nanos) == expected {
		return true, false
	}
	// Older Android Java NIO FileTime can truncate kernel mtime to
	// microseconds. Acceptance of this precise alternate representation
	// requires a full-content preflight before enqueue.
	roundedNanos := nanos / 1000 * 1000
	javaMicros = roundedNanos != nanos && fingerprint(roundedNanos) == expected
	return javaMicros, javaMicros
}

func androidStageIdentityMatches(info fs.FileInfo, expected string) bool {
	matched, _ := androidStageIdentityPrecision(info, expected)
	return matched
}

// The stamp is process-local, never sent to Dart or saved. It includes the
// original full native timestamps, even when WDS1 used the Java NIO precision.
func (q *transferQueue) androidStagePreflightStamp(spec transferSpec, info fs.FileInfo) string {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || st.Nlink != 1 {
		return ""
	}
	value := fmt.Sprintf("%q\n%q\n%q\n%q\n%q\n%q\n%d\n%d\n%d\n%d\n%d\n%d\n%d\n%d\n%d\n",
		q.owner, spec.Local, spec.Family, spec.Path, spec.StagedIdentity, spec.StagedContentSha256,
		st.Dev, st.Ino, st.Mode, st.Nlink, st.Size, st.Mtim.Sec, st.Mtim.Nsec, st.Ctim.Sec, st.Ctim.Nsec)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
}

func (q *transferQueue) preflightAndroidStages(ctx context.Context, specs []transferSpec) error {
	for i := range specs {
		spec := &specs[i]
		if spec.StagedIdentity == "" && spec.StagedContentSha256 == "" {
			continue
		}
		if !q.androidProofs || !spec.Upload || spec.Dir || !lowerHexToken(spec.StagedIdentity, 64) ||
			!lowerHexToken(spec.StagedContentSha256, 64) {
			return fs.ErrInvalid
		}
		spec.androidStagePreflight = ""
		info, err := os.Lstat(spec.Local)
		if err != nil {
			return err
		}
		t := &transfer{transferView: transferView{transferSpec: *spec}}
		if !q.verifyAndroidStage(t, info) {
			return fs.ErrInvalid
		}
		_, javaMicros := androidStageIdentityPrecision(info, spec.StagedIdentity)
		if !javaMicros {
			continue
		}
		stamp := q.androidStagePreflightStamp(*spec, info)
		f, err := os.Open(spec.Local)
		if err != nil {
			return err
		}
		opened, err := f.Stat()
		if stamp == "" || err != nil || q.androidStagePreflightStamp(*spec, opened) != stamp {
			f.Close()
			return fs.ErrInvalid
		}
		_, verified := q.androidStageDigest(ctx, t, f, opened)
		after, err := f.Stat()
		f.Close()
		pathInfo, pathErr := os.Lstat(spec.Local)
		if !verified || err != nil || pathErr != nil ||
			q.androidStagePreflightStamp(*spec, after) != stamp ||
			q.androidStagePreflightStamp(*spec, pathInfo) != stamp {
			return fs.ErrInvalid
		}
		spec.androidStagePreflight = stamp
	}
	return nil
}

func (q *transferQueue) acceptAndroidStage(t *transfer, info fs.FileInfo) bool {
	if !q.verifyAndroidStage(t, info) {
		return false
	}
	_, javaMicros := androidStageIdentityPrecision(info, t.StagedIdentity)
	return !javaMicros || t.androidStagePreflight != "" &&
		q.androidStagePreflightStamp(t.transferSpec, info) == t.androidStagePreflight
}

func (q *transferQueue) verifyAndroidStage(t *transfer, info fs.FileInfo) bool {
	root, err := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(q.file)))
	if err != nil {
		return false
	}
	base := filepath.Join(root, "recoverable-uploads-v1", q.owner)
	rel, err := filepath.Rel(base, t.Local)
	parts := strings.Split(rel, string(filepath.Separator))
	if err != nil || len(parts) != 3 || !androidSlotID(parts[0]) || parts[1] != "data" || !validLeaf(parts[2]) {
		return false
	}
	for _, dir := range []string{filepath.Dir(base), base, filepath.Join(base, parts[0]), filepath.Join(base, parts[0], "data")} {
		d, err := os.Lstat(dir)
		if err != nil || !d.IsDir() {
			return false
		}
	}
	return lowerHexToken(q.owner, 32) && info.Size() == t.Size && androidStageIdentityMatches(info, t.StagedIdentity)
}

// Both local digests represent the same bytes from the upload descriptor;
// MD5 is used only to correlate the provider's existing receipt field.
func (q *transferQueue) androidStageDigest(ctx context.Context, t *transfer, f *os.File, info fs.FileInfo) (string, bool) {
	if !q.verifyAndroidStage(t, info) {
		return "", false
	}
	sha, md := sha256.New(), md5.New()
	r := io.NewSectionReader(f, 0, t.Size)
	buf := make([]byte, 128<<10)
	var size int64
	for {
		if ctx.Err() != nil {
			return "", false
		}
		n, err := r.Read(buf)
		size += int64(n)
		if n != 0 {
			sha.Write(buf[:n])
			md.Write(buf[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", false
		}
	}
	after, err := f.Stat()
	if err != nil || size != t.Size || !q.verifyAndroidStage(t, after) || fmt.Sprintf("%x", sha.Sum(nil)) != t.StagedContentSha256 {
		return "", false
	}
	return fmt.Sprintf("%x", md.Sum(nil)), true
}
