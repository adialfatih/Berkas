package foundation

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
)

func TestStageFullDevice(t *testing.T) {
	file, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := receive(file, strings.NewReader("uji"), 3); !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("write ke media penuh: %v", err)
	}
}

func TestUpgradeAndRecoverTransfers(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "data")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	old, err := sql.Open("sqlite", filepath.Join(dir, "filesharing.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(initialSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`INSERT INTO accounts(id,username,display_name,password_hash,role,active) VALUES(1,'uji','Uji','hash','employee',1);
		INSERT INTO items(id,owner_id,kind,name) VALUES(1,1,'folder','Sebelumnya')`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.DB.Close()
	// Simulate staging links left on either side of the publish transaction,
	// plus a committed deletion whose content still needs to be unlinked.
	keys := []string{strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 32)}
	for i, key := range keys {
		path := filepath.Join(store.FilesDir, key)
		if err := os.WriteFile(path, []byte("uji"), 0600); err != nil {
			t.Fatal(err)
		}
		if i != 2 {
			if err := os.Link(path, filepath.Join(store.TempDir, "upload-"+key)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := store.DB.Exec(`INSERT INTO items(parent_id,owner_id,kind,name,original_name,storage_id,size_bytes) VALUES(1,1,'file','asli','asli',?,3)`, keys[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec("INSERT INTO removed_blobs VALUES(?)", keys[2]); err != nil {
		t.Fatal(err)
	}
	lock, err := store.AcquireStorage()
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if second, err := store.AcquireStorage(); err == nil {
		second.Close()
		t.Fatal("dua server menguasai storage yang sama")
	}
	entries, err := os.ReadDir(store.FilesDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != keys[1] {
		t.Fatal(entries, err)
	}
	entries, err = os.ReadDir(store.TempDir)
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	var path string
	if err := store.DB.QueryRow("SELECT p.name||'/'||f.name FROM items f JOIN items p ON p.id=f.parent_id").Scan(&path); err != nil || path != "Sebelumnya/asli" {
		t.Fatal(path, err)
	}
}

func TestConcurrentFolderUpload(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	if _, err := s.DB.Exec("INSERT INTO accounts(id,username,display_name,password_hash,role,active) VALUES(1,'uji','Uji','hash','employee',1)"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, key := range []int{1, 2, 1, 2} {
		wg.Add(1)
		go func(key int) {
			defer wg.Done()
			err := s.Upload(context.Background(), 1, 0, fmt.Sprintf("Arsip/Mei/%d", key), fmt.Sprintf("%032x", key), 3, strings.NewReader("uji"))
			if err != nil {
				t.Error(err)
			}
		}(key)
	}
	wg.Wait()
	var n int
	if err := s.DB.QueryRow("SELECT count(*) FROM items").Scan(&n); err != nil || n != 4 {
		t.Fatal(n, err)
	}
}

func TestRetryAfterBusyCommit(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	ctx := context.Background()
	if _, err := s.DB.Exec("INSERT INTO accounts(id,username,display_name,password_hash,role,active) VALUES(1,'uji','Uji','hash','employee',1)"); err != nil {
		t.Fatal(err)
	}
	reader, err := s.DB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err := reader.ExecContext(ctx, "BEGIN DEFERRED"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := reader.QueryRowContext(ctx, "SELECT count(*) FROM items").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("PRAGMA busy_timeout=25"); err != nil {
		t.Fatal(err)
	}
	upload := func() error { return s.Upload(ctx, 1, 0, "uji", strings.Repeat("1", 32), 3, strings.NewReader("uji")) }
	if err := upload(); err == nil {
		t.Fatal("commit saat ada kunci baca seharusnya gagal")
	}
	if _, err := reader.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(s.FilesDir)
	if err != nil || len(left) != 0 {
		t.Fatal("sisa commit gagal", left, err)
	}
	if err := upload(); err != nil {
		t.Fatal("retry setelah kunci dilepas", err)
	}
}
