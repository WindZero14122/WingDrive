package app

import (
	"encoding/json"
	"testing"
)

func TestSpacePresence(t *testing.T) {
	for _, tc := range []struct {
		payload                       string
		knownAvailable, knownCapacity bool
		available, capacity           uint64
	}{
		{`{"available":0,"capacity":0}`, true, true, 0, 0},
		{`{"available":null,"capacity":42}`, false, true, 0, 42},
		{`{"available":"0","capacity":-1}`, false, false, 0, 0},
		{`{"maxFilesize":42}`, false, false, 0, 0},
	} {
		var envelope struct {
			spaceFields
			MaxFileSize int64 `json:"maxFilesize"`
		}
		if err := json.Unmarshal([]byte(tc.payload), &envelope); err != nil {
			t.Fatal(err)
		}
		got := envelope.space()
		if got.AvailableKnown != tc.knownAvailable || got.CapacityKnown != tc.knownCapacity || got.Available != tc.available || got.Capacity != tc.capacity {
			t.Fatalf("bad presence for %s: %#v", tc.payload, got)
		}
		if tc.payload == `{"maxFilesize":42}` && envelope.MaxFileSize != 42 {
			t.Fatal("family max size changed")
		}
	}
}
