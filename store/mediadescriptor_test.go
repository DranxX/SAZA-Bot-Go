package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestMediaDescriptorRoundTrip(t *testing.T) {
	InitMediaDescriptor(filepath.Join(t.TempDir(), "descriptors.db"))
	SaveMediaDescriptor("msg-persist-1", []byte{1, 2, 3, 4}, time.Hour)

	got, ok := LoadMediaDescriptor("msg-persist-1")
	if !ok || len(got) != 4 {
		t.Fatalf("descriptor not recovered: ok=%v len=%d", ok, len(got))
	}
	if _, ok := LoadMediaDescriptor("missing"); ok {
		t.Fatal("missing id must not load")
	}
}

func TestMediaDescriptorExpiry(t *testing.T) {
	InitMediaDescriptor(filepath.Join(t.TempDir(), "descriptors.db"))
	SaveMediaDescriptor("msg-expired", []byte{9}, -time.Hour)
	if _, ok := LoadMediaDescriptor("msg-expired"); ok {
		t.Fatal("expired descriptor must not load")
	}
}

func TestMediaDescriptorUpsert(t *testing.T) {
	InitMediaDescriptor(filepath.Join(t.TempDir(), "descriptors.db"))
	SaveMediaDescriptor("msg-upsert", []byte{1}, time.Hour)
	SaveMediaDescriptor("msg-upsert", []byte{2, 2}, time.Hour)
	got, ok := LoadMediaDescriptor("msg-upsert")
	if !ok || len(got) != 2 || got[0] != 2 {
		t.Fatalf("upsert did not replace the descriptor: %v", got)
	}
}

func TestAssociatedRoundTrip(t *testing.T) {
	InitMediaDescriptor(filepath.Join(t.TempDir(), "descriptors.db"))
	SaveAssociated("parent-a", "child-1", 1, []byte{1}, time.Hour)
	SaveAssociated("parent-a", "child-0", 0, []byte{0}, time.Hour)
	// Redelivery of the same child must replace, not duplicate.
	SaveAssociated("parent-a", "child-1", 1, []byte{9}, time.Hour)

	got := LoadAssociated("parent-a")
	if len(got) != 2 {
		t.Fatalf("harus 2 child, dapat %d", len(got))
	}
	if got[0].ChildID != "child-0" || got[1].ChildID != "child-1" {
		t.Fatalf("urutan message_index salah: %+v", got)
	}
	if len(got[1].Descriptor) != 1 || got[1].Descriptor[0] != 9 {
		t.Fatalf("upsert child gagal: %v", got[1].Descriptor)
	}
	if got := LoadAssociated("parent-none"); got != nil {
		t.Fatalf("parent unknown harus nil, dapat %d", len(got))
	}
}

func TestAssociatedExpiry(t *testing.T) {
	InitMediaDescriptor(filepath.Join(t.TempDir(), "descriptors.db"))
	SaveAssociated("parent-exp", "child-exp", -1, []byte{1}, -time.Hour)
	if got := LoadAssociated("parent-exp"); got != nil {
		t.Fatalf("child kedaluwarsa harus tidak dimuat, dapat %d", len(got))
	}
}

func TestRecentDescriptorsNewestFirst(t *testing.T) {
	InitMediaDescriptor(filepath.Join(t.TempDir(), "descriptors.db"))
	SaveMediaDescriptor("old", []byte{1}, time.Hour)
	SaveMediaDescriptor("new", []byte{2}, 2*time.Hour)
	SaveMediaDescriptor("gone", []byte{3}, -time.Hour)

	got := RecentDescriptors(10)
	if len(got) != 2 {
		t.Fatalf("harus 2 descriptor hidup, dapat %d", len(got))
	}
	if got[0].ChildID != "new" || got[1].ChildID != "old" {
		t.Fatalf("urutan terbaru dulu salah: %+v", got)
	}
	if got := RecentDescriptors(0); got != nil {
		t.Fatal("limit 0 harus nil")
	}
}
