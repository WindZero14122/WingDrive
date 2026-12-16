package main

import "testing"

func TestProfileNickname(t *testing.T) {
	for _, name := range []string{"130 0000 0001", "name@example.org", "a\u202Eb", "x\ny", "１３９００００００００"} {
		if safeNickname(name) {
			t.Fatal("sensitive nickname allowed")
		}
	}
	if !safeNickname("小翼12") {
		t.Fatal("ordinary nickname rejected")
	}
}
