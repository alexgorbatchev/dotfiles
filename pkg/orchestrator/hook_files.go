package orchestrator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/devtools"
	"github.com/alexgorbatchev/dotfiles/pkg/drift"
	"github.com/alexgorbatchev/dotfiles/pkg/fs"
	"github.com/alexgorbatchev/dotfiles/pkg/registry"
	"github.com/alexgorbatchev/dotfiles/pkg/vm"
	"github.com/google/uuid"
)

type hookFilesystem struct {
	*fs.ToolMutations
	orch    *Orchestrator
	ctx     context.Context
	tool    string
	project *config.ProjectConfig
}

func (h *hookFilesystem) WriteTextEdit(path, before, after string) error {
	return h.orch.withHookFileLock(h.ctx, h.project, func(context.Context) error {
		return h.writeTextEdit(path, before, after)
	})
}

func (h *hookFilesystem) writeTextEdit(path, before, after string) error {
	path, err := h.Abs(path)
	if err != nil {
		return err
	}
	info, err := fs.InspectMutationPath(h.FS, path)
	if err != nil {
		return err
	}
	if info == nil || !info.Mode().IsRegular() {
		return fmt.Errorf("cannot edit %q: expected a regular file", path)
	}
	current, err := h.ReadFile(path)
	if err != nil {
		return err
	}
	if string(current) != before {
		return fmt.Errorf("file %q changed while computing the replacement", path)
	}
	if h.IsWorkspace(path) {
		return h.WriteFileUnderLock(path, []byte(after), info.Mode().Perm())
	}
	if h.orch.reg == nil {
		return fmt.Errorf("tool filesystem registry unavailable")
	}
	state, err := h.orch.reg.GetFileState(h.ctx, path)
	if err != nil {
		return err
	}
	if state != nil && state.ToolName == h.tool && state.ContentHash != nil {
		return h.WriteFileUnderLock(path, []byte(after), info.Mode().Perm())
	}
	if state != nil && state.ToolName != h.tool && state.ContentHash != nil {
		return fmt.Errorf("cannot edit %q: the file belongs to %s", path, state.ToolName)
	}
	edits, err := drift.TextEdits(before, after)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(edits)
	if err != nil {
		return err
	}
	patchID := uuid.NewString()
	journal, err := hookEditPath(h.project, patchID)
	if err != nil {
		return err
	}
	if _, err := fs.InspectMutationPath(h.FS, journal); err != nil {
		return err
	}
	if err := h.FS.MkdirAll(filepath.Dir(journal), 0700); err != nil {
		return err
	}
	if err := fs.ReplaceToolText(h.FS, journal, encoded, 0600); err != nil {
		return err
	}
	beforeHash := fs.HashContent(current)
	// Commit the recovery record before the edit. Patch contents live in a
	// private file so state log exports cannot expose users' configuration.
	if err := h.orch.reg.WithTx(h.ctx, func(tx *sql.Tx) error {
		return h.orch.reg.RecordFileOperation(h.ctx, tx, &registry.FileOperationRecord{
			ToolName: h.tool, FilePath: path, OperationType: registry.TextEditOperation,
			FileType: registry.TextEditOperation, OperationID: patchID, ContentHash: &beforeHash,
			CreatedAt: time.Now().UnixMilli(),
		})
	}); err != nil {
		return errors.Join(err, h.FS.Remove(journal))
	}
	return fs.ReplaceToolText(h.FS, path, []byte(after), info.Mode().Perm())
}

func hookEditPath(projCfg *config.ProjectConfig, id string) (string, error) {
	if _, err := uuid.Parse(id); err != nil {
		return "", fmt.Errorf("invalid hook edit identifier: %w", err)
	}
	return filepath.Join(projCfg.Paths.GeneratedDir, ".hook-files", "edits", id+".json"), nil
}

func (o *Orchestrator) revertHookTextEdits(ctx context.Context, toolName string, cfgPaths *config.ProjectConfig) error {
	ops, err := o.reg.GetFileOperations(ctx, registry.FileOperationFilter{
		ToolName: toolName, OperationType: registry.TextEditOperation,
	})
	if err != nil {
		return err
	}
	blocked := make(map[string]bool)
	for _, op := range ops {
		journal, err := hookEditPath(cfgPaths, op.OperationID)
		if err != nil {
			return err
		}
		if _, err := fs.InspectMutationPath(o.fs, journal); err != nil {
			return err
		}
		if !blocked[op.FilePath] {
			reverted, err := o.revertHookTextEdit(ctx, toolName, cfgPaths, op, journal)
			if err != nil {
				return err
			}
			blocked[op.FilePath] = !reverted
		}
		if err := o.reg.WithTx(ctx, func(tx *sql.Tx) error {
			return o.reg.ClearTextEdit(ctx, tx, op.ID)
		}); err != nil {
			return err
		}
		if err := o.fs.Remove(journal); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("removing private reversal data: %w", err)
		}
	}
	return nil
}

func (o *Orchestrator) revertHookTextEdit(ctx context.Context, toolName string, projCfg *config.ProjectConfig, op *registry.FileOperationRecord, journal string) (bool, error) {
	path := op.FilePath
	info, err := fs.InspectMutationPath(o.fs, path)
	if err != nil {
		return false, err
	}
	if info == nil {
		return true, nil
	}
	if !info.Mode().IsRegular() {
		o.leaveInPlace(toolName, projCfg, path, "it is no longer the file edited by the hook")
		return false, nil
	}
	state, err := o.reg.GetFileState(ctx, path)
	if err != nil {
		return false, err
	}
	if state != nil && state.ToolName != toolName && state.ContentHash != nil {
		o.leaveInPlace(toolName, projCfg, path, "the file now belongs to another tool")
		return false, nil
	}
	current, err := o.fs.ReadFile(path)
	if err != nil {
		return false, err
	}
	if op.ContentHash == nil {
		return false, fmt.Errorf("recorded edit for %q has no reversal data", path)
	}
	if fs.HashContent(current) == *op.ContentHash {
		return true, nil
	}
	patch, err := fs.InspectMutationPath(o.fs, journal)
	if err != nil {
		return false, err
	}
	if patch == nil || !patch.Mode().IsRegular() || patch.Mode().Perm()&0077 != 0 {
		return false, fmt.Errorf("private reversal data unavailable for %q", path)
	}
	data, err := o.fs.ReadFile(journal)
	if err != nil {
		return false, fmt.Errorf("reading reversal for %q: %w", path, err)
	}
	var edits []drift.TextEdit
	if err := json.Unmarshal(data, &edits); err != nil {
		return false, fmt.Errorf("reading reversal for %q: %w", path, err)
	}
	updated, err := drift.RevertTextEdits(string(current), edits)
	if err != nil {
		o.leaveInPlace(toolName, projCfg, path, err.Error())
		return false, nil
	}
	return true, fs.ReplaceToolText(fs.Untracked(o.fs), path, []byte(updated), info.Mode().Perm())
}

// withHookFileLock serializes the ownership check and mutation across hooks
// in this project, even when installs run in separate CLI processes.
func (o *Orchestrator) withHookFileLock(ctx context.Context, projCfg *config.ProjectConfig, run func(context.Context) error) error {
	store := devtools.New(o.fs, filepath.Join(projCfg.Paths.GeneratedDir, ".hook-files"))
	return store.WithLock(ctx, "mutations", run)
}

func (o *Orchestrator) runHooks(ctx context.Context, event string, tool *config.ToolConfig, projCfg *config.ProjectConfig, hookCtx vm.HookContext) error {
	if config.IsDryRunEnabled(ctx) || tool == nil {
		return nil
	}
	if !vm.HasHook(tool, event) {
		return nil
	}
	workspaces := []string{hookCtx.StagingDir, hookCtx.ExtractDir}
	if !isExternallyManaged(tool.InstallationMethod) {
		workspaces = append(workspaces, hookCtx.InstalledDir)
	}
	lock := func(action func() error) error {
		return o.withHookFileLock(ctx, projCfg, func(context.Context) error { return action() })
	}
	tracked := o.getTrackedFS(ctx, nil, tool.Name, "").ForToolMutations(ctx, workspaces...).WithLock(lock)
	return vm.RunHook(ctx, o.logger, &hookFilesystem{
		ToolMutations: tracked,
		orch:          o,
		ctx:           ctx,
		tool:          tool.Name,
		project:       projCfg,
	}, o.runner, tool, projCfg, event, hookCtx, o.target, vm.WithHookEvaluator(o.evaluator))
}
