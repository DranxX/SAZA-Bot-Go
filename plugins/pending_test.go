package plugins

import (
	"testing"
	"time"
)

func TestPendingArmAndTake(t *testing.T) {
	ClearPending("628aaa")
	ArmPending("628aaa", "demo", "x", time.Minute)

	p, ok := TakePending("628aaa", "demo")
	if !ok || p.Data != "x" {
		t.Fatalf("arm/take gagal: %+v %v", p, ok)
	}
	if _, ok := TakePending("628aaa", "demo"); ok {
		t.Fatal("slot harus habis setelah diambil")
	}
}

// Aksi yang berbeda tidak boleh mencuri slot milik alur lain.
func TestPendingIgnoresOtherAction(t *testing.T) {
	ClearPending("628bbb")
	ArmPending("628bbb", "rstc-set", "", time.Minute)

	if _, ok := TakePending("628bbb", "confirm-delete"); ok {
		t.Fatal("aksi lain tidak boleh mengambil slot")
	}
	if _, ok := PeekPending("628bbb"); !ok {
		t.Fatal("slot harus tetap ada untuk aksi yang benar")
	}
}

func TestPendingExpires(t *testing.T) {
	ClearPending("628ccc")
	ArmPending("628ccc", "demo", "", -time.Second) // sudah kedaluwarsa
	if _, ok := TakePending("628ccc", "demo"); ok {
		t.Fatal("slot kedaluwarsa tidak boleh dipakai")
	}
}

// Arm ulang menimpa intent sebelumnya.
func TestPendingNewestWins(t *testing.T) {
	ClearPending("628ddd")
	ArmPending("628ddd", "a", "1", time.Minute)
	ArmPending("628ddd", "b", "2", time.Minute)

	if _, ok := TakePending("628ddd", "a"); ok {
		t.Fatal("intent lama harus tertimpa")
	}
	if p, ok := TakePending("628ddd", "b"); !ok || p.Data != "2" {
		t.Fatal("intent terbaru harus menang")
	}
}

func TestPendingEmptySenderIgnored(t *testing.T) {
	ArmPending("", "demo", "", time.Minute)
	if _, ok := PeekPending(""); ok {
		t.Fatal("sender kosong tidak boleh membuat slot")
	}
}
