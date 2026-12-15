package app

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRangeValidation(t *testing.T) {
	for _, c := range []struct {
		code     int
		interval string
		ok       bool
	}{{200, "", false}, {206, "bytes 0-99/100", false}, {206, "bytes 30-99/101", false}, {206, "bytes 30-99/100", true}} {
		resp := &http.Response{StatusCode: c.code, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{"Content-Range": {c.interval}}}
		body, err := openResponse(30, 100, resp, nil)
		if body != nil {
			body.Close()
		}
		if c.ok != (err == nil) || err != nil && !errors.Is(err, ErrRange) {
			t.Fatal(c, err)
		}
	}
}
