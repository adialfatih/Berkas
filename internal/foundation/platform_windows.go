//go:build windows

package foundation

import (
	"os"
	"path/filepath"
	"syscall"
)

// Windows cannot flush a directory handle; NTFS commits renames in its journal.
func syncDir(string) error { return nil }

// lockStorage opens a lock file without sharing, so a second Berkas process
// fails with a sharing violation until the first one exits.
func lockStorage(dir string) (*os.File, error) {
	path, err := syscall.UTF16PtrFromString(filepath.Join(dir, "..", "berkas.kunci"))
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
		syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), "berkas.kunci"), nil
}
