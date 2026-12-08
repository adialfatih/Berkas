package main

import (
	"context"
	"filesharing/internal/accounts"
	"filesharing/internal/foundation"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenListenerUnixSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fs.sock")
	first, err := openListener("unix:" + path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := openListener("unix:" + path); err == nil || !strings.Contains(err.Error(), "dipakai") {
		t.Fatalf("soket aktif harus ditolak, err=%v", err)
	}
	// A socket file left behind by a crashed process is replaced.
	first.(*net.UnixListener).SetUnlinkOnClose(false)
	first.Close()
	second, err := openListener("unix:" + path)
	if err != nil {
		t.Fatalf("soket basi tidak diganti: %v", err)
	}
	second.Close()
}

func TestResetPasswordRevokesSessions(t *testing.T) {
	root := t.TempDir()
	if err := initAdmin(root, "bos"); err != nil {
		t.Fatal(err)
	}
	store, err := foundation.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.DB.Close()
	ctx := context.Background()
	if err := accounts.ResetPassword(ctx, store.DB, "bos", "sandi-lama-panjang"); err != nil {
		t.Fatal(err)
	}
	token, err := accounts.Login(ctx, store.DB, "BOS", "sandi-lama-panjang")
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.ResetPassword(ctx, store.DB, "bos", "sandi-baru-panjang"); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.Current(ctx, store.DB, token); err == nil {
		t.Fatal("sesi lama masih berlaku setelah reset")
	}
	if _, err := accounts.Login(ctx, store.DB, "bos", "sandi-lama-panjang"); err == nil {
		t.Fatal("kata sandi lama masih diterima")
	}
	if _, err := accounts.Login(ctx, store.DB, "bos", "sandi-baru-panjang"); err != nil {
		t.Fatal(err)
	}
	if err := accounts.ResetPassword(ctx, store.DB, "tidak-ada", "sandi-baru-panjang"); err == nil {
		t.Fatal("akun tak dikenal harus ditolak")
	}
	list, err := accounts.List(ctx, store.DB)
	if err != nil || len(list) != 1 || list[0].Role != "admin" || !list[0].Active {
		t.Fatalf("daftar akun %+v err=%v", list, err)
	}
}
