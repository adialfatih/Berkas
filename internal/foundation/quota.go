package foundation

import (
	"context"
	"errors"
)

// Quota is the storage each account may fill with its own files.
const Quota int64 = 10 << 30

// ErrStorageBusy means another Berkas process already serves this storage.
var ErrStorageBusy = errors.New("penyimpanan sedang dipakai proses Berkas lain")

var ErrQuota = errors.New("Kuota penyimpanan 10 GB Anda tidak cukup untuk file ini. Hapus file yang tidak diperlukan atau hubungi admin.")

// UsedBytes is the total size of files the account owns.
func (s *Store) UsedBytes(ctx context.Context, owner int64) (int64, error) {
	var used int64
	err := s.DB.QueryRowContext(ctx, "SELECT coalesce(sum(size_bytes),0) FROM items WHERE owner_id=? AND kind='file'", owner).Scan(&used)
	return used, err
}

type StoredFile struct {
	Name string
	Size int64
}

// Usage lists the account's files and counts its folders for the storage summary.
func (s *Store) Usage(ctx context.Context, owner int64) ([]StoredFile, int, error) {
	var folders int
	if err := s.DB.QueryRowContext(ctx, "SELECT count(*) FROM items WHERE owner_id=? AND kind='folder'", owner).Scan(&folders); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT name,size_bytes FROM items WHERE owner_id=? AND kind='file'", owner)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var files []StoredFile
	for rows.Next() {
		var f StoredFile
		if err := rows.Scan(&f.Name, &f.Size); err != nil {
			return nil, 0, err
		}
		files = append(files, f)
	}
	return files, folders, rows.Err()
}

// checkQuota refuses a new file that would take the owner past Quota. A retry
// of an upload that already finished is left to the idempotent path.
func (s *Store) checkQuota(ctx context.Context, owner, size int64, token string) error {
	var used int64
	var retry bool
	err := s.DB.QueryRowContext(ctx, `SELECT coalesce(sum(size_bytes),0),
		EXISTS(SELECT 1 FROM items WHERE owner_id=?1 AND upload_token=?2)
		FROM items WHERE owner_id=?1 AND kind='file'`, owner, token).Scan(&used, &retry)
	if err != nil {
		return err
	}
	if !retry && used+size > s.Quota {
		return ErrQuota
	}
	return nil
}
