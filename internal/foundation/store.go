package foundation

import (
	"database/sql"
	_ "embed"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const OfficeRoot = "/data/project/filesharing"

//go:embed 001_foundation.sql
var initialSchema string

//go:embed 002_transfers.sql
var transferSchema string

//go:embed 003_sharing.sql
var sharingSchema string

//go:embed 004_password_change.sql
var passwordChangeSchema string

//go:embed 005_activity.sql
var activitySchema string

const SchemaVersion = 5

type Store struct {
	DB       *sql.DB
	FilesDir string
	TempDir  string
	// Quota is the per-account limit; Open sets it to the office default.
	Quota int64
}

func Open(root string) (*Store, error) {
	if root == "" {
		return nil, fmt.Errorf("direktori penyimpanan kosong")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	data := filepath.Join(root, "data")
	store := &Store{
		FilesDir: filepath.Join(root, "storage", "files"),
		TempDir:  filepath.Join(root, "storage", "tmp"),
		Quota:    Quota,
	}
	for _, dir := range []string{filepath.Join(root, "bin"), data, store.FilesDir, store.TempDir} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}
	// SQLite URIs use forward slashes; a Windows path C:\x becomes file:///C:/x.
	dbPath := filepath.ToSlash(filepath.Join(data, "filesharing.db"))
	if !strings.HasPrefix(dbPath, "/") {
		dbPath = "/" + dbPath
	}
	uri := url.URL{Scheme: "file", Path: dbPath}
	query := url.Values{"_pragma": {"busy_timeout(5000)", "foreign_keys(ON)"}, "_txlock": {"immediate"}}
	uri.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrasi SQLite: %w", err)
	}
	store.DB = db
	if err := store.backfillTimes(); err != nil {
		db.Close()
		return nil, fmt.Errorf("mengisi waktu unggah: %w", err)
	}
	return store, nil
}

func migrate(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err := tx.Exec(initialSchema); err != nil {
			return err
		}
		fallthrough
	case 1:
		if _, err := tx.Exec(transferSchema); err != nil {
			return err
		}
		fallthrough
	case 2:
		if _, err := tx.Exec(sharingSchema); err != nil {
			return err
		}
		fallthrough
	case 3:
		if _, err := tx.Exec(passwordChangeSchema); err != nil {
			return err
		}
		fallthrough
	case 4:
		if _, err := tx.Exec(activitySchema); err != nil {
			return err
		}
	case SchemaVersion:
	default:
		return fmt.Errorf("versi skema %d belum didukung", version)
	}
	return tx.Commit()
}

// backfillTimes gives items created before version 5 a time: a file takes the
// modification time of its stored content, which is when its upload finished;
// a folder takes the earliest time found inside it, or now.
func (s *Store) backfillTimes() error {
	rows, err := s.DB.Query("SELECT id,storage_id FROM items WHERE created_at IS NULL AND kind='file'")
	if err != nil {
		return err
	}
	type stamp struct {
		id int64
		at int64
	}
	var stamps []stamp
	for rows.Next() {
		var id int64
		var key string
		if err := rows.Scan(&id, &key); err != nil {
			rows.Close()
			return err
		}
		at := time.Now().Unix()
		if info, err := os.Stat(filepath.Join(s.FilesDir, key)); err == nil {
			at = info.ModTime().Unix()
		}
		stamps = append(stamps, stamp{id, at})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, st := range stamps {
		// updated_at is set directly; the trigger only reacts to name or parent changes.
		if _, err := tx.Exec("UPDATE items SET created_at=?,updated_at=? WHERE id=?", st.at, st.at, st.id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE items SET created_at=coalesce((SELECT min(c.created_at) FROM items c WHERE c.parent_id=items.id),unixepoch())
		WHERE created_at IS NULL`); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE items SET updated_at=created_at WHERE updated_at IS NULL"); err != nil {
		return err
	}
	return tx.Commit()
}
