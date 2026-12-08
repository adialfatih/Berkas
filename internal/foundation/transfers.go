package foundation

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

var (
	ErrIncomplete = errors.New("Transfer belum lengkap. Coba unggah kembali.")
	ErrUploadID   = errors.New("Identitas unggahan tidak valid.")
	blobID        = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func removeIfPresent(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Persist only after the complete body has reached the staging file.
func receive(dst io.Writer, src io.Reader, size int64) error {
	if size < 0 {
		return ErrIncomplete
	}
	n, err := io.CopyN(dst, src, size)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return ErrIncomplete
	}
	if err != nil {
		return err
	}
	var extra [1]byte
	read, err := io.ReadFull(src, extra[:])
	if n != size || read != 0 || err == nil {
		return ErrIncomplete
	}
	if !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func (s *Store) Upload(ctx context.Context, owner, parent int64, path, token string, size int64, src io.Reader) (resultErr error) {
	parts, err := splitPath(path)
	if err != nil {
		return err
	}
	if !blobID.MatchString(token) {
		return ErrUploadID
	}
	if err := s.CheckFolder(ctx, owner, parent); err != nil {
		return err
	}
	if err := s.checkQuota(ctx, owner, size, token); err != nil {
		return err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	key := hex.EncodeToString(random[:])
	tmp := filepath.Join(s.TempDir, "upload-"+key)
	file, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	// After publication the staging name also acts as the recovery record.
	cleanTemp := true
	defer func() {
		if cleanTemp {
			if cleanupErr := removeIfPresent(tmp); cleanupErr != nil {
				resultErr = errors.Join(resultErr, cleanupErr)
			}
		}
	}()
	err = receive(file, src, size)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	tx, err := s.beginFileWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.close()
	var active bool
	if err := tx.QueryRowContext(ctx, "SELECT active FROM accounts WHERE id=?", owner).Scan(&active); err != nil {
		return err
	}
	if !active {
		return sql.ErrNoRows
	}
	name := parts[len(parts)-1]
	var previousName string
	var previousSize int64
	err = tx.QueryRowContext(ctx, "SELECT original_name,size_bytes FROM items WHERE owner_id=? AND upload_token=?", owner, token).Scan(&previousName, &previousSize)
	if err == nil {
		if previousName != name || previousSize != size {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	// Uploads that ran side by side are counted again before publishing.
	var used int64
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(sum(size_bytes),0) FROM items WHERE owner_id=? AND kind='file'", owner).Scan(&used); err != nil {
		return err
	}
	if used+size > s.Quota {
		return ErrQuota
	}
	parent, err = makeFolders(ctx, tx.Tx, owner, parent, parts[:len(parts)-1], true)
	if err != nil {
		return err
	}
	if err := available(ctx, tx.Tx, owner, parent, 0, name); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO items(owner_id,parent_id,kind,name,original_name,storage_id,size_bytes,upload_token)
		VALUES(?,nullif(?,0),'file',?,?,?,?,?)`, owner, parent, name, name, key, size, token)
	if err != nil {
		return err
	}
	// Keep the staging directory entry durable before linking into permanent storage.
	if err := syncDir(s.TempDir); err != nil {
		return err
	}
	if err := os.Link(tmp, filepath.Join(s.FilesDir, key)); err != nil {
		return err
	}
	cleanTemp = false
	if err := syncDir(s.FilesDir); err != nil {
		tx.close()
		return errors.Join(err, s.recoverUpload(key))
	}
	if err := tx.commit(); err != nil {
		return errors.Join(err, s.recoverUpload(key))
	}
	cleanTemp = true
	return nil
}

// A staging link can survive a crash on either side of the SQLite commit.
func (s *Store) recoverUpload(key string) error {
	var published bool
	if err := s.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM items WHERE storage_id=?)", key).Scan(&published); err != nil {
		return err
	}
	if !published {
		if err := removeIfPresent(filepath.Join(s.FilesDir, key)); err != nil {
			return err
		}
		if err := syncDir(s.FilesDir); err != nil {
			return err
		}
	}
	return removeIfPresent(filepath.Join(s.TempDir, "upload-"+key))
}

func (s *Store) purgeBlob(ctx context.Context, key string) error {
	if !blobID.MatchString(key) {
		return fmt.Errorf("ID penyimpanan tidak valid")
	}
	if err := removeIfPresent(filepath.Join(s.FilesDir, key)); err != nil {
		return err
	}
	if err := syncDir(s.FilesDir); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "DELETE FROM removed_blobs WHERE storage_id=?", key)
	return err
}

// AcquireStorage is held by the serving process until shutdown. Bootstrap commands
// only open the database and never sweep another process's in-flight uploads.
func (s *Store) AcquireStorage() (*os.File, error) {
	lock, err := os.Open(s.TempDir)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, fmt.Errorf("mengunci penyimpanan unggahan: %w", err)
	}
	if err := s.recoverStorage(); err != nil {
		lock.Close()
		return nil, err
	}
	return lock, nil
}

func (s *Store) recoverStorage() error {
	entries, err := os.ReadDir(s.TempDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		key, ok := strings.CutPrefix(entry.Name(), "upload-")
		if ok && blobID.MatchString(key) {
			if err := s.recoverUpload(key); err != nil {
				return err
			}
		}
	}
	for {
		var key string
		err := s.DB.QueryRow("SELECT storage_id FROM removed_blobs LIMIT 1").Scan(&key)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := s.purgeBlob(context.Background(), key); err != nil {
			return err
		}
	}
}
