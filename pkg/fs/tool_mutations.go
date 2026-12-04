package fs

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

const (
	ToolFileType      = "tool-file"
	ToolDirectoryType = "tool-directory"
	ToolSymlinkType   = "tool-symlink"
)

// ToolMutations routes ephemeral writes to the lifecycle workspace and records
// external writes with the tool's identity. Reads use the same filesystem.
type ToolMutations struct {
	FS
	tracked    *TrackedFileSystem
	ctx        context.Context
	workspaces []string
	lock       func(func() error) error
}

// ForToolMutations scopes direct lifecycle mutations to a tool and its disposable
// workspaces. A workspace may also be a single ephemeral download path.
func (t *TrackedFileSystem) ForToolMutations(ctx context.Context, workspaces ...string) *ToolMutations {
	var roots []string
	for _, root := range workspaces {
		if root == "" {
			continue
		}
		if path, err := t.Abs(root); err == nil {
			roots = append(roots, path)
		}
	}
	return &ToolMutations{FS: Untracked(t), tracked: t, ctx: ctx, workspaces: roots}
}

// WithLock serializes public mutations with other writers using the same lock.
// Read-only calls and shell subprocesses do not hold the filesystem lock.
func (m *ToolMutations) WithLock(lock func(func() error) error) *ToolMutations {
	scoped := *m
	scoped.lock = lock
	return &scoped
}

func (m *ToolMutations) locked(action func() error) error {
	if m.lock != nil {
		return m.lock(action)
	}
	return action()
}

func (m *ToolMutations) IsWorkspace(path string) bool {
	for _, root := range m.workspaces {
		relative, err := filepath.Rel(root, path)
		if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// InspectMutationPath checks parents with Lstat before the leaf. Walking in
// root-to-leaf order prevents an aliased ancestor from hiding a different file.
func InspectMutationPath(fsys FS, path string) (os.FileInfo, error) {
	parent := filepath.Dir(path)
	if parent != path {
		info, err := InspectMutationPath(fsys, parent)
		if err != nil {
			return nil, err
		}
		if info != nil && !info.IsDir() {
			return nil, fmt.Errorf("parent %q is not a real directory", parent)
		}
	}
	info, err := fsys.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return info, err
}

func (m *ToolMutations) owned(path string, info os.FileInfo) error {
	if m.tracked.reg == nil {
		return fmt.Errorf("tool filesystem registry unavailable")
	}
	state, err := m.tracked.reg.GetFileState(m.ctx, path)
	if err != nil {
		return err
	}
	if state == nil || state.ToolName != m.tracked.toolName {
		return fmt.Errorf("refusing to change %q: the path belongs to the user or another tool", path)
	}
	switch {
	case info.Mode().IsRegular() && state.ContentHash != nil:
		data, err := m.FS.ReadFile(path)
		if err != nil {
			return err
		}
		if HashContent(data) == *state.ContentHash {
			return nil
		}
	case info.Mode()&os.ModeSymlink != 0 && (state.LastOperation == "symlink" || state.FileType == ToolSymlinkType) && state.TargetPath != nil:
		target, err := m.FS.Readlink(path)
		if err != nil {
			return err
		}
		if target == *state.TargetPath {
			return nil
		}
	case info.IsDir() && (state.LastOperation == "mkdir" || state.FileType == ToolDirectoryType):
		return nil
	}
	return fmt.Errorf("refusing to change %q: the recorded artifact has changed or cannot be verified", path)
}

func (m *ToolMutations) mutate(path, fileType string, allowLink bool, operation func(FS, string) error) error {
	path, err := m.Abs(path)
	if err != nil {
		return err
	}
	info, err := InspectMutationPath(m.FS, path)
	if err != nil {
		return err
	}
	if info != nil && info.Mode()&os.ModeSymlink != 0 && !allowLink {
		return fmt.Errorf("refusing to write through symbolic link %q", path)
	}
	if m.IsWorkspace(path) {
		return operation(m.FS, path)
	}
	if info != nil {
		if err := m.owned(path, info); err != nil {
			return err
		}
	}
	rollback, err := m.snapshot(path, info)
	if err != nil {
		return err
	}
	attempted := false
	err = m.record(fileType, func(fsys *TrackedFileSystem) error {
		attempted = true
		return operation(fsys, path)
	})
	if err != nil && attempted {
		return errors.Join(err, rollback())
	}
	return err
}

// snapshot holds enough information to recover a leaf operation rejected by
// the registry.
func (m *ToolMutations) snapshot(path string, info os.FileInfo) (func() error, error) {
	if info == nil {
		return func() error {
			err := m.FS.Remove(path)
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}, nil
	}
	if info.Mode().IsRegular() {
		before, err := m.FS.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return func() error {
			current, err := m.FS.Lstat(path)
			if err == nil && current.Mode() == info.Mode() {
				data, err := m.FS.ReadFile(path)
				if err == nil && bytes.Equal(data, before) {
					return nil
				}
			}
			return ReplaceToolText(m.FS, path, before, info.Mode().Perm())
		}, nil
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := m.FS.Readlink(path)
		if err != nil {
			return nil, err
		}
		return func() error {
			if current, err := m.FS.Readlink(path); err == nil && current == target {
				return nil
			}
			if err := m.FS.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return m.FS.Symlink(target, path)
		}, nil
	}
	return func() error {
		if err := m.FS.MkdirAll(path, info.Mode().Perm()); err != nil {
			return err
		}
		return m.FS.Chmod(path, info.Mode().Perm())
	}, nil
}

func (m *ToolMutations) record(fileType string, operation func(*TrackedFileSystem) error) error {
	if m.tracked.reg == nil {
		return fmt.Errorf("tool filesystem registry unavailable")
	}
	return m.tracked.reg.WithTx(m.ctx, func(tx *sql.Tx) error {
		return operation(m.tracked.WithTx(m.ctx, tx).WithFileType(fileType))
	})
}

// Streaming writes and hard links require their own ownership rules before
// they can be exposed to hooks.
func (m *ToolMutations) Create(string) (io.WriteCloser, error) {
	return nil, errors.ErrUnsupported
}

func (m *ToolMutations) OpenFile(string, int, os.FileMode) (io.WriteCloser, error) {
	return nil, errors.ErrUnsupported
}

func (m *ToolMutations) Link(string, string) error {
	return errors.ErrUnsupported
}

func (m *ToolMutations) WriteFile(path string, data []byte, mode os.FileMode) error {
	return m.locked(func() error { return m.writeFile(path, data, mode) })
}

// WriteFileUnderLock writes a file while the caller holds the scoped lock.
func (m *ToolMutations) WriteFileUnderLock(path string, data []byte, mode os.FileMode) error {
	return m.writeFile(path, data, mode)
}

func (m *ToolMutations) writeFile(path string, data []byte, mode os.FileMode) error {
	return m.mutate(path, ToolFileType, false, func(fsys FS, path string) error {
		return fsys.WriteFile(path, data, mode)
	})
}

func (m *ToolMutations) CopyFile(source, destination string) error {
	return m.locked(func() error { return m.copyFile(source, destination) })
}

func (m *ToolMutations) copyFile(source, destination string) error {
	destination, err := m.Abs(destination)
	if err != nil {
		return err
	}
	if err := m.mkdirAll(filepath.Dir(destination), 0755); err != nil {
		return err
	}
	return m.mutate(destination, ToolFileType, true, func(fsys FS, path string) error {
		return fsys.CopyFile(source, path)
	})
}

func (m *ToolMutations) Symlink(target, path string) error {
	return m.locked(func() error { return m.symlink(target, path) })
}

func (m *ToolMutations) symlink(target, path string) error {
	return m.mutate(path, ToolSymlinkType, true, func(fsys FS, path string) error {
		return fsys.Symlink(target, path)
	})
}

func (m *ToolMutations) Chmod(path string, mode os.FileMode) error {
	return m.locked(func() error { return m.chmod(path, mode) })
}

func (m *ToolMutations) chmod(path string, mode os.FileMode) error {
	return m.mutate(path, "", false, func(fsys FS, path string) error {
		return fsys.Chmod(path, mode)
	})
}

func (m *ToolMutations) MkdirAll(path string, mode os.FileMode) error {
	return m.locked(func() error { return m.mkdirAll(path, mode) })
}

func (m *ToolMutations) mkdirAll(path string, mode os.FileMode) error {
	path, err := m.Abs(path)
	if err != nil {
		return err
	}
	info, err := InspectMutationPath(m.FS, path)
	if err != nil {
		return err
	}
	if info != nil {
		if !info.IsDir() {
			return fmt.Errorf("cannot create directory %q: another entry exists", path)
		}
		return nil
	}
	if m.IsWorkspace(path) {
		return m.FS.MkdirAll(path, mode)
	}
	if parent := filepath.Dir(path); parent != path {
		if err := m.mkdirAll(parent, mode); err != nil {
			return err
		}
	} else {
		return m.FS.MkdirAll(path, mode)
	}
	return m.mutate(path, ToolDirectoryType, false, func(fsys FS, path string) error {
		return fsys.MkdirAll(path, mode)
	})
}

func (m *ToolMutations) Remove(path string) error {
	return m.locked(func() error { return m.remove(path) })
}

func (m *ToolMutations) remove(path string) error {
	return m.mutate(path, "", true, func(fsys FS, path string) error {
		return fsys.Remove(path)
	})
}

type mutationEntry struct {
	path string
	mode os.FileMode
}

// tree collects children before parents and verifies ownership before any
// external mutation can remove or move part of the tree.
func (m *ToolMutations) tree(path string, info os.FileInfo, verify bool, entries *[]mutationEntry) error {
	if verify {
		if err := m.owned(path, info); err != nil {
			return err
		}
	}
	if info.IsDir() {
		names, err := m.FS.ReadDir(path)
		if err != nil {
			return err
		}
		for _, name := range names {
			child := filepath.Join(path, name)
			childInfo, err := m.FS.Lstat(child)
			if err != nil {
				return err
			}
			if err := m.tree(child, childInfo, verify, entries); err != nil {
				return err
			}
		}
	} else if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("unsupported file type at %q: %s", path, info.Mode())
	}
	*entries = append(*entries, mutationEntry{path, info.Mode()})
	return nil
}

func (m *ToolMutations) RemoveAll(path string) error {
	return m.locked(func() error { return m.removeAll(path) })
}

func (m *ToolMutations) removeAll(path string) error {
	path, err := m.Abs(path)
	if err != nil {
		return err
	}
	info, err := InspectMutationPath(m.FS, path)
	if err != nil || info == nil {
		return err
	}
	if m.IsWorkspace(path) {
		return m.FS.RemoveAll(path)
	}
	var entries []mutationEntry
	if err := m.tree(path, info, true, &entries); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := m.remove(entry.path); err != nil {
			return err
		}
	}
	return nil
}

func (m *ToolMutations) Rename(source, destination string) error {
	return m.locked(func() error { return m.rename(source, destination) })
}

func (m *ToolMutations) rename(source, destination string) error {
	source, err := m.Abs(source)
	if err != nil {
		return err
	}
	src, err := InspectMutationPath(m.FS, source)
	if err != nil {
		return err
	}
	if src == nil {
		return fmt.Errorf("renaming %q: %w", source, os.ErrNotExist)
	}
	destination, err = m.Abs(destination)
	if err != nil {
		return err
	}
	sourceIsScratch := m.IsWorkspace(source)
	destIsScratch := m.IsWorkspace(destination)
	if source == destination {
		return nil
	}
	dst, err := InspectMutationPath(m.FS, destination)
	if err != nil {
		return err
	}
	if sourceIsScratch && destIsScratch {
		return m.FS.Rename(source, destination)
	}
	var entries []mutationEntry
	if err := m.tree(source, src, !sourceIsScratch, &entries); err != nil {
		return err
	}
	if dst != nil {
		if dst.IsDir() || src.IsDir() {
			return fmt.Errorf("refusing to move a directory over an existing path: %q", destination)
		}
		if !destIsScratch {
			if err := m.owned(destination, dst); err != nil {
				return err
			}
		}
	}
	restore, err := m.snapshot(destination, dst)
	if err != nil {
		return err
	}
	moved := false
	err = m.record(ToolFileType, func(tracked *TrackedFileSystem) error {
		if err := m.FS.Rename(source, destination); err != nil {
			return err
		}
		moved = true
		for _, entry := range entries {
			if !sourceIsScratch {
				if err := tracked.RecordRemoved(entry.path); err != nil {
					return err
				}
			}
			if !destIsScratch {
				target := destination + strings.TrimPrefix(entry.path, source)
				if err := trackMovedEntry(tracked, target, entry.mode); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil && moved {
		if moveBackErr := m.FS.Rename(destination, source); moveBackErr != nil {
			return errors.Join(err, moveBackErr)
		}
		return errors.Join(err, restore())
	}
	return err
}

func trackMovedEntry(tracked *TrackedFileSystem, path string, mode os.FileMode) error {
	switch {
	case mode.IsDir():
		return tracked.WithFileType(ToolDirectoryType).recordOperation(operationDetails{opType: "mkdir", path: path})
	case mode&os.ModeSymlink != 0:
		target, err := tracked.Readlink(path)
		if err != nil {
			return err
		}
		return tracked.WithFileType(ToolSymlinkType).RecordExistingSymlink(target, path)
	default:
		return tracked.RecordExistingFile(path)
	}
}

// ReplaceToolText writes a complete file before replacing the destination. A
// failed write or close leaves the previous contents at the original path.
func ReplaceToolText(fsys FS, path string, data []byte, mode os.FileMode) (err error) {
	temp := filepath.Join(filepath.Dir(path), ".dotfiles-edit-"+uuid.NewString())
	file, err := fsys.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			removeErr := fsys.Remove(temp)
			if !errors.Is(removeErr, os.ErrNotExist) {
				err = errors.Join(err, removeErr)
			}
		}
	}()
	if err = WriteAndClose(file, bytes.NewReader(data)); err != nil {
		return err
	}
	if err = fsys.Chmod(temp, mode); err != nil {
		return err
	}
	return fsys.Rename(temp, path)
}
