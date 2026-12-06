package secrets

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/alexgorbatchev/dotfiles/pkg/fs"
)

func verifyTrustedDir(fsys fs.FS, dir string) error {
	if fsys == nil {
		return fmt.Errorf("filesystem is nil")
	}
	info, err := fs.Untracked(fsys).Lstat(dir)
	if err != nil {
		return fmt.Errorf("inspecting directory %q: %w", dir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("directory %q must not be a symbolic link", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("path %q is not a directory", dir)
	}
	return verifyTrustedInfo(dir, info)
}

func verifyTrustedFile(fsys fs.FS, path string) error {
	if fsys == nil {
		return fmt.Errorf("filesystem is nil")
	}
	info, err := fs.Untracked(fsys).Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("file %q must not be a symbolic link", path)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("path %q must be a regular file", path)
	}
	return verifyTrustedInfo(path, info)
}

func refuseSymlinkIfExists(fsys fs.FS, path string) error {
	info, err := fs.Untracked(fsys).Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("inspecting path %q: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to follow symbolic link at %q", path)
	}
	return nil
}

func atomicWriteUntracked(fsys fs.FS, path string, data []byte, perm os.FileMode) error {
	if fsys == nil {
		return fmt.Errorf("filesystem is nil")
	}
	untracked := fs.Untracked(fsys)
	dir := filepath.Dir(path)
	if err := verifyTrustedDir(untracked, dir); err != nil {
		return err
	}
	if err := refuseSymlinkIfExists(untracked, path); err != nil {
		return err
	}

	var suffixBytes [8]byte
	if _, err := rand.Read(suffixBytes[:]); err != nil {
		return fmt.Errorf("generating temporary filename suffix: %w", err)
	}
	tmpPath := fmt.Sprintf("%s.tmp.%s", path, hex.EncodeToString(suffixBytes[:]))

	f, err := untracked.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return fmt.Errorf("creating temporary file %q: %w", tmpPath, err)
	}
	if err := fs.WriteAndClose(f, bytes.NewReader(data)); err != nil {
		_ = untracked.Remove(tmpPath)
		return fmt.Errorf("writing temporary file %q: %w", tmpPath, err)
	}
	if err := untracked.Chmod(tmpPath, perm); err != nil {
		_ = untracked.Remove(tmpPath)
		return fmt.Errorf("setting permissions on %q: %w", tmpPath, err)
	}
	if err := untracked.Rename(tmpPath, path); err != nil {
		_ = untracked.Remove(tmpPath)
		return fmt.Errorf("committing %q: %w", path, err)
	}
	return nil
}
