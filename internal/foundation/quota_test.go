package foundation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestQuotaPerAccount(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	s.Quota = 10
	if _, err := s.DB.Exec(`INSERT INTO accounts(id,username,display_name,password_hash,role,active)
		VALUES(1,'rina','Rina','h','employee',1),(2,'budi','Budi','h','employee',1)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	up := func(owner int64, name string, size int, key int) error {
		return s.Upload(ctx, owner, 0, name, fmt.Sprintf("%032x", key), int64(size), strings.NewReader(strings.Repeat("x", size)))
	}
	if err := up(1, "a.txt", 6, 1); err != nil {
		t.Fatal(err)
	}
	if err := up(1, "b.txt", 5, 2); !errors.Is(err, ErrQuota) {
		t.Fatalf("melebihi kuota: %v", err)
	}
	if err := up(1, "b.txt", 4, 3); err != nil {
		t.Fatalf("tepat di batas: %v", err)
	}
	// Mengulang unggahan yang sudah selesai tetap berhasil walau kuota penuh.
	if err := up(1, "a.txt", 6, 1); err != nil {
		t.Fatalf("ulang unggahan selesai: %v", err)
	}
	// Kuota dihitung per akun.
	if err := up(2, "a.txt", 10, 4); err != nil {
		t.Fatalf("akun lain: %v", err)
	}
	if used, err := s.UsedBytes(ctx, 1); err != nil || used != 10 {
		t.Fatalf("pemakaian rina = %d, %v", used, err)
	}
	files, folders, err := s.Usage(ctx, 1)
	if err != nil || len(files) != 2 || folders != 0 {
		t.Fatalf("rincian: %v %d %v", files, folders, err)
	}
	// File yang ditolak tidak meninggalkan berkas sementara atau tersimpan.
	entries, _ := s.listDir(s.TempDir)
	if entries != 0 {
		t.Fatalf("sisa berkas sementara: %d", entries)
	}
}

// The commit-time check also stops uploads that passed the early check together.
func TestQuotaCheckedAtCommit(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	s.Quota = 10
	if _, err := s.DB.Exec(`INSERT INTO accounts(id,username,display_name,password_hash,role,active) VALUES(1,'rina','Rina','h','employee',1)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// Body reader that lets another upload finish while this one is streaming.
	other := func() {
		if err := s.Upload(ctx, 1, 0, "lain.txt", fmt.Sprintf("%032x", 2), 6, strings.NewReader("xxxxxx")); err != nil {
			t.Error(err)
		}
	}
	err = s.Upload(ctx, 1, 0, "ini.txt", fmt.Sprintf("%032x", 1), 6, &hookReader{r: strings.NewReader("yyyyyy"), hook: other})
	if !errors.Is(err, ErrQuota) {
		t.Fatalf("unggahan bersamaan melewati kuota: %v", err)
	}
	if used, _ := s.UsedBytes(ctx, 1); used != 6 {
		t.Fatalf("pemakaian = %d", used)
	}
}

type hookReader struct {
	r    *strings.Reader
	hook func()
}

func (h *hookReader) Read(p []byte) (int, error) {
	if h.hook != nil {
		h.hook()
		h.hook = nil
	}
	return h.r.Read(p)
}

func (s *Store) listDir(dir string) (int, error) {
	entries, err := os.ReadDir(dir)
	return len(entries), err
}

func TestActivityUpgradeBackfillsTimes(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	// Turunkan ke versi 4: buang tabel dan kolom milik versi 5.
	if _, err := s.DB.Exec(`DROP TRIGGER items_stamp_insert; DROP TRIGGER items_stamp_update;
		DROP TABLE file_events; DROP TABLE admin_removals;
		ALTER TABLE items DROP COLUMN created_at; ALTER TABLE items DROP COLUMN updated_at;
		INSERT INTO accounts(id,username,display_name,password_hash,role,active) VALUES(1,'rina','Rina','h','employee',1);
		INSERT INTO items(id,owner_id,name,kind) VALUES(1,1,'Arsip','folder');
		INSERT INTO items(id,owner_id,parent_id,name,original_name,kind,storage_id,size_bytes)
			VALUES(2,1,1,'memo.txt','memo.txt','file','0123456789abcdef0123456789abcdef',3);
		PRAGMA user_version = 4;`); err != nil {
		t.Fatal(err)
	}
	stored := filepath.Join(s.FilesDir, "0123456789abcdef0123456789abcdef")
	if err := os.WriteFile(stored, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	uploaded := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	if err := os.Chtimes(stored, uploaded, uploaded); err != nil {
		t.Fatal(err)
	}
	s.DB.Close()
	for range 2 {
		s, err = Open(root)
		if err != nil {
			t.Fatal(err)
		}
		var version int
		var fileAt, fileUpd, folderAt int64
		s.DB.QueryRow("PRAGMA user_version").Scan(&version)
		s.DB.QueryRow("SELECT created_at,updated_at FROM items WHERE id=2").Scan(&fileAt, &fileUpd)
		s.DB.QueryRow("SELECT created_at FROM items WHERE id=1").Scan(&folderAt)
		if version != SchemaVersion || fileAt != uploaded.Unix() || fileUpd != fileAt || folderAt != fileAt {
			t.Fatalf("versi %d, file %d/%d, folder %d, ingin %d", version, fileAt, fileUpd, folderAt, uploaded.Unix())
		}
		// Ganti nama memperbarui waktu ubah lewat trigger.
		if _, err := s.DB.Exec("UPDATE items SET name='memo baru.txt' WHERE id=2"); err != nil {
			t.Fatal(err)
		}
		s.DB.QueryRow("SELECT updated_at FROM items WHERE id=2").Scan(&fileUpd)
		if fileUpd < time.Now().Unix()-5 {
			t.Fatal("waktu ubah tidak diperbarui")
		}
		s.DB.Exec("UPDATE items SET updated_at=created_at WHERE id=2")
		s.DB.Close()
	}
}
