package mobilevault

import (
	"bytes"
	"testing"
)

func TestPipeAndRestart(t *testing.T) {
	key := bytes.Repeat([]byte{10, 0}, 16)
	pipe := bytes.NewBuffer(append(key, []byte("request\n")...))
	v, err := Start(pipe)
	if err != nil || pipe.String() != "request\n" {
		t.Fatal("framing")
	}
	if _, err := Start(bytes.NewReader(key[:31])); err == nil {
		t.Fatal("short key")
	}
	data := []byte("private queue metadata")
	first, _ := v.Crypt("tasks-a", data, true)
	second, _ := v.Crypt("tasks-a", data, true)
	if bytes.Equal(first, second) || bytes.Contains(first, data) {
		t.Fatal("encryption")
	}
	reopened, _ := Start(bytes.NewReader(key))
	raw, err := reopened.Crypt("tasks-a", first, false)
	if err != nil || !bytes.Equal(raw, data) {
		t.Fatal("restart")
	}
	if _, err := reopened.Crypt("tasks-b", first, false); err == nil {
		t.Fatal("account substitution")
	}
	wrong, _ := Start(bytes.NewReader(make([]byte, 32)))
	if _, err := wrong.Crypt("tasks-a", first, false); err == nil {
		t.Fatal("wrong key")
	}
	first[0] ^= 1
	if _, err := reopened.Crypt("tasks-a", first, false); err == nil {
		t.Fatal("tampering")
	}
}
