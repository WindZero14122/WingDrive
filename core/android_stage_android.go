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
func androidStageIdentity(info fs.FileInfo) string {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || st.Nlink != 1 {
		return ""
	}
	v := fmt.Sprintf("WDS1\n%d\n%d\n%d\n%d\n%d\n%d\n", st.Dev, st.Ino, st.Size, st.Mtim.Sec, st.Mtim.Nsec, st.Ctim.Sec)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(v)))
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
	return lowerHexToken(q.owner, 32) && info.Size() == t.Size && androidStageIdentity(info) == t.StagedIdentity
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
