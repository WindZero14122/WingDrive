package upload

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPersonalGeometryBoundaries(t *testing.T) {
	const u int64 = SliceSize
	for _, c := range []struct{ size, width int64 }{{0, u}, {1, u}, {999 * u, u}, {999*u + 1, 2 * u}, {1998 * u, 2 * u}, {1998*u + 1, 5 * u}, {1999 * 5 * u, 5 * u}, {1999*5*u + 1, 6 * u}, {49150705091, 5 * u}, {200 << 30, 11 * u}, {math.MaxInt64, (1 + (math.MaxInt64-1)/(1999*u)) * u}} {
		if got := PersonalSliceBytes(c.size); got != c.width {
			t.Errorf("%d: got %d want %d", c.size, got, c.width)
		}
	}
}

func TestMultipartHashMatchesExactlySegments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "example")
	input := []byte("0123456789")
	if err := os.WriteFile(path, input, 0600); err != nil {
		t.Fatal(err)
	}
	src, err := NewFile("p", path, "f", false)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	s := src.(*fileSource)
	// Exercise exactly the real file source's hash and slice readers with tiny segments.
	s.sliceBytes = 4
	s.partNames = make([]string, 3)
	whole := fmt.Sprintf("%X", md5.Sum(input))
	if got := s.MD5(); got != whole {
		t.Fatal(got)
	}
	hashes := []string{}
	for i, part := range [][]byte{input[:4], input[4:8], input[8:]} {
		p := s.Part(int64(i))
		got, err := io.ReadAll(p.Data())
		sum := md5.Sum(part)
		if err != nil || !bytes.Equal(got, part) || p.Name() != base64.StdEncoding.EncodeToString(sum[:]) {
			t.Fatal(i)
		}
		hashes = append(hashes, fmt.Sprintf("%X", sum))
	}
	if got, want := s.SliceMD5(), fmt.Sprintf("%X", md5.Sum([]byte(strings.Join(hashes, "\n")))); got != want {
		t.Fatalf("%s != %s", got, want)
	}
	if s.Part(-1) != nil || s.Part(3) != nil {
		t.Fatal("out-of-range part")
	}
}

type offsetRecorder struct{ last int64 }

func (r *offsetRecorder) ReadAt(buf []byte, offset int64) (int, error) {
	r.last = offset
	clear(buf)
	return len(buf), nil
}

func TestActualArchiveFinalOffsetWithoutCreatingArchive(t *testing.T) {
	const size int64 = 49150705091
	r := &offsetRecorder{}
	const width int64 = 50 << 20
	sec := sliceReader(r, size, width, 937)
	if sec.Size() != 24919491 {
		t.Fatal(sec.Size())
	}
	var b [1]byte
	if _, err := sec.Read(b[:]); err != nil || r.last != 937*width {
		t.Fatal(err, r.last)
	}
	if _, err := sec.ReadAt(b[:], sec.Size()-1); err != nil || r.last != size-1 {
		t.Fatal(err, r.last)
	}
	if _, err := sec.ReadAt(b[:], sec.Size()); err != io.EOF {
		t.Fatal(err)
	}
}
