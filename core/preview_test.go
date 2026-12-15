package main

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestTextPreview(t *testing.T) {
	prefix := strings.Repeat("a", (256<<10)-2)
	result, err := textPreview(strings.NewReader(prefix + "中文"))
	if err != nil {
		t.Fatal(err)
	}
	m := result.(map[string]any)
	if m["text"] != prefix || m["truncated"] != true {
		t.Fatal("split UTF8")
	}
	for _, bad := range []string{"binary\x00data", "\xff"} {
		if _, err := textPreview(strings.NewReader(bad)); !errors.Is(err, errPreview) {
			t.Fatal("accepted binary")
		}
	}
}
func TestThumbnailSize(t *testing.T) {
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 600, 400))); err != nil {
		t.Fatal(err)
	}
	data, err := thumbnail(raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 192 || cfg.Height != 128 {
		t.Fatal(cfg, err)
	}
}
