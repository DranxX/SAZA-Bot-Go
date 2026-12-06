package plugins

// Tests for .rstc selector resolution: empty = one random sticker,
// "all" = every stored sticker, N = the N-th sticker.

import "testing"

func TestRSTCPickRandomSingle(t *testing.T) {
	const total = 20
	seen := map[int]bool{}
	for i := 0; i < 500; i++ {
		indices, errMsg := rstcPick(total, "")
		if errMsg != "" {
			t.Fatalf("random pick error: %q", errMsg)
		}
		if len(indices) != 1 || indices[0] < 0 || indices[0] >= total {
			t.Fatalf("random pick invalid: %v", indices)
		}
		seen[indices[0]] = true
	}
	// 500 draws over 20 slots should touch more than one slot; a constant
	// index would mean the random path is broken.
	if len(seen) < 2 {
		t.Fatalf("random pick always returned %v", seen)
	}
}

func TestRSTCPickExplicitNumber(t *testing.T) {
	indices, errMsg := rstcPick(20, "13")
	if errMsg != "" || len(indices) != 1 || indices[0] != 12 {
		t.Fatalf("sticker 13 harus index 12, dapat %v (%q)", indices, errMsg)
	}
	indices, errMsg = rstcPick(20, " 1 ")
	if errMsg != "" || len(indices) != 1 || indices[0] != 0 {
		t.Fatalf("sticker 1 harus index 0, dapat %v (%q)", indices, errMsg)
	}
}

func TestRSTCPickAll(t *testing.T) {
	indices, errMsg := rstcPick(20, "ALL")
	if errMsg != "" {
		t.Fatalf("all error: %q", errMsg)
	}
	if len(indices) != 20 {
		t.Fatalf("all harus 20 index, dapat %d", len(indices))
	}
	for i, idx := range indices {
		if idx != i {
			t.Fatalf("index ke-%d harus %d, dapat %d", i, i, idx)
		}
	}
}

func TestRSTCPickRejectsBadSelector(t *testing.T) {
	for _, bad := range []string{"0", "-3", "21", "abc", "1 2"} {
		if _, errMsg := rstcPick(20, bad); errMsg == "" {
			t.Fatalf("selector %q harus ditolak", bad)
		}
	}
	if _, errMsg := rstcPick(0, ""); errMsg == "" {
		t.Fatal("storage kosong harus error")
	}
}
