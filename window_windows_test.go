package main

import (
	"slices"
	"testing"
)

func TestBrowserPlacementReceipt(t *testing.T) {
	for _, tc := range []struct {
		name    string
		windows []uintptr
		fail    int
		ok      bool
		layers  []uintptr
	}{
		{"missing", nil, 0, false, nil},
		{"ambiguous", []uintptr{1, 2}, 0, false, nil},
		{"first failed", []uintptr{1}, 1, false, []uintptr{hwndTopmost}},
		{"release failed", []uintptr{1}, 2, false, []uintptr{hwndTopmost, hwndNoTopmost, hwndNoTopmost}},
		{"both accepted", []uintptr{1}, 0, true, []uintptr{hwndTopmost, hwndNoTopmost}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var called []uintptr
			ok := placeBrowser(tc.windows, func(h uintptr) bool { return h == 1 }, func(h, layer uintptr) bool {
				if h != 1 {
					t.Fatal("wrong HWND")
				}
				called = append(called, layer)
				return len(called) != tc.fail
			})
			if tc.ok != ok || !slices.Equal(tc.layers, called) {
				t.Fatalf("placement ok=%t calls=%v", ok, called)
			}
		})
	}
	if placeBrowser([]uintptr{1}, func(uintptr) bool { return false }, func(uintptr, uintptr) bool { t.Fatal("still minimized"); return true }) {
		t.Fatal("unrestored window")
	}
}
