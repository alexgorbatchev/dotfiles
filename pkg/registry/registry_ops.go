package registry

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// GetFileOperations queries file operations filtering by provided parameters.
func (r *Registry) GetFileOperations(ctx context.Context, filter FileOperationFilter) ([]*FileOperationRecord, error) {
	query := "SELECT id, tool_name, operation_type, file_path, target_path, file_type, metadata, size_bytes, permissions, created_at, operation_id, content_hash, block_id, target_mode FROM file_operations WHERE 1=1"
	var args []any

	if filter.ToolName != "" {
		query += " AND tool_name = ?"
		args = append(args, filter.ToolName)
	}
	if filter.OperationType != "" {
		query += " AND operation_type = ?"
		args = append(args, filter.OperationType)
	}
	if filter.FileType != "" {
		query += " AND file_type = ?"
		args = append(args, filter.FileType)
	}
	if filter.FilePath != "" {
		query += " AND file_path = ?"
		args = append(args, filter.FilePath)
	}
	if filter.CreatedAfter != 0 {
		query += " AND created_at > ?"
		args = append(args, filter.CreatedAfter)
	}
	if filter.CreatedBefore != 0 {
		query += " AND created_at < ?"
		args = append(args, filter.CreatedBefore)
	}
	if filter.OperationID != "" {
		query += " AND operation_id = ?"
		args = append(args, filter.OperationID)
	}
	if filter.BlockID != "" {
		query += " AND block_id = ?"
		args = append(args, filter.BlockID)
	}

	query += " ORDER BY created_at DESC, id DESC"

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying file operations: %w", err)
	}
	defer rows.Close()

	var records []*FileOperationRecord
	for rows.Next() {
		var rec FileOperationRecord
		err := rows.Scan(
			&rec.ID,
			&rec.ToolName,
			&rec.OperationType,
			&rec.FilePath,
			&rec.TargetPath,
			&rec.FileType,
			&rec.Metadata,
			&rec.SizeBytes,
			&rec.Permissions,
			&rec.CreatedAt,
			&rec.OperationID,
			&rec.ContentHash,
			&rec.BlockID,
			&rec.TargetMode,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning file operation record: %w", err)
		}
		records = append(records, &rec)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return records, nil
}

// GetFileStatesForTool computes active file states for a given tool name, returned in stable alphabetical order.
func (r *Registry) GetFileStatesForTool(ctx context.Context, toolName string) ([]*FileState, error) {
	ops, err := r.GetFileOperations(ctx, FileOperationFilter{ToolName: toolName})
	if err != nil {
		return nil, err
	}
	return foldFileStates(ops), nil
}

// GetFileStates computes the active file state of every path the registry tracks,
// across all tools, in stable alphabetical order. A path whose latest operation is
// a removal is absent, so the result is the set of files currently managed rather
// than the operation history.
func (r *Registry) GetFileStates(ctx context.Context) ([]*FileState, error) {
	ops, err := r.GetFileOperations(ctx, FileOperationFilter{})
	if err != nil {
		return nil, err
	}
	return foldFileStates(ops), nil
}

// foldFileStates replays ops, which GetFileOperations returns newest first, from
// oldest to newest and keeps one state per path. A removal drops the path so a
// later write starts a fresh state. A leading "~" is expanded so records written
// with either spelling of a home path fold onto the same key.
func foldFileStates(ops []*FileOperationRecord) []*FileState {
	uHome, _ := os.UserHomeDir()

	fileStates := make(map[string]*FileState)
	for i := len(ops) - 1; i >= 0; i-- {
		op := ops[i]
		keyPath := op.FilePath
		if uHome != "" && strings.HasPrefix(keyPath, "~") {
			keyPath = filepath.Join(uHome, keyPath[1:])
		}

		if op.OperationType == TextEditOperation {
			continue
		}
		if op.OperationType == "rm" {
			delete(fileStates, keyPath)
			delete(fileStates, op.FilePath)
			continue
		}
		state, exists := fileStates[keyPath]
		if !exists {
			state = &FileState{FilePath: keyPath}
			fileStates[keyPath] = state
		}
		state.apply(op)
	}

	states := make([]*FileState, 0, len(fileStates))
	for _, s := range fileStates {
		states = append(states, s)
	}

	sort.Slice(states, func(i, j int) bool {
		return states[i].FilePath < states[j].FilePath
	})

	return states
}

// apply folds one non-removal operation into the state. Attributes the operation
// does not carry keep their previous value.
func (s *FileState) apply(op *FileOperationRecord) {
	s.LastOperation = op.OperationType
	s.LastModified = op.CreatedAt
	if op.ToolName != "" {
		s.ToolName = op.ToolName
	}
	if op.FileType != "" {
		s.FileType = op.FileType
	}
	if op.TargetPath != nil {
		s.TargetPath = op.TargetPath
	}
	if op.Metadata != nil {
		s.Metadata = op.Metadata
	}
	if op.SizeBytes != nil {
		s.SizeBytes = op.SizeBytes
	}
	if op.Permissions != nil {
		s.Permissions = op.Permissions
	}
	if op.ContentHash != nil {
		s.ContentHash = op.ContentHash
	}
	if op.BlockID != nil {
		s.BlockID = op.BlockID
	}
	if op.TargetMode != nil {
		s.TargetMode = op.TargetMode
	}
}

// GetBlockState returns the recorded state of one managed block within a file.
//
// A shared file such as ~/.ssh/config can hold blocks belonging to several tools, so
// the drift engine asks for a block by its own identity rather than folding every
// operation on the path into a single state. Nil means nothing has ever written that
// block, which is how a first run tells itself apart from a later one.
func (r *Registry) GetBlockState(ctx context.Context, filePath, blockID string) (*FileState, error) {
	ops, err := r.GetFileOperations(ctx, FileOperationFilter{FilePath: filePath, BlockID: blockID})
	if err != nil {
		return nil, err
	}
	if len(ops) == 0 || ops[0].OperationType == "rm" {
		return nil, nil
	}

	state := &FileState{FilePath: filePath}
	for i := len(ops) - 1; i >= 0; i-- {
		state.apply(ops[i])
	}
	return state, nil
}

// GetFileState returns active file state for a specific file path.
func (r *Registry) GetFileState(ctx context.Context, filePath string) (*FileState, error) {
	ops, err := r.GetFileOperations(ctx, FileOperationFilter{FilePath: filePath})
	if err != nil {
		return nil, err
	}

	if len(ops) == 0 {
		return nil, nil
	}

	if ops[0].OperationType == "rm" {
		return nil, nil
	}

	var state *FileState
	for i := len(ops) - 1; i >= 0; i-- {
		op := ops[i]
		if op.OperationType == TextEditOperation {
			continue
		}
		if op.OperationType == "rm" {
			state = nil
			continue
		}
		if state == nil {
			state = &FileState{FilePath: filePath}
		}
		state.apply(op)
	}

	return state, nil
}

// GetRegisteredTools queries distinct tool names registered in active (non-deleted) file operations.
func (r *Registry) GetRegisteredTools(ctx context.Context) ([]string, error) {
	ops, err := r.GetFileOperations(ctx, FileOperationFilter{})
	if err != nil {
		return nil, fmt.Errorf("getting registered tools: %w", err)
	}

	latestOperationByFilePath := make(map[string]*FileOperationRecord)
	for _, op := range ops {
		if op.OperationType == TextEditOperation {
			continue
		}
		if _, exists := latestOperationByFilePath[op.FilePath]; !exists {
			latestOperationByFilePath[op.FilePath] = op
		}
	}

	toolSet := make(map[string]bool)
	for _, op := range latestOperationByFilePath {
		if op.OperationType != "rm" {
			toolSet[op.ToolName] = true
		}
	}

	var tools []string
	for t := range toolSet {
		tools = append(tools, t)
	}
	sort.Strings(tools)
	return tools, nil
}

type ValidationResult struct {
	Valid    bool     `json:"valid"`
	Issues   []string `json:"issues"`
	Repaired []string `json:"repaired"`
}

// Compact removes redundant file operation records for files that were ultimately deleted.
func (r *Registry) Compact(ctx context.Context, tx *sql.Tx) error {
	if tx == nil {
		return ErrTransactionRequired
	}

	deletedOps, err := r.GetFileOperations(ctx, FileOperationFilter{OperationType: "rm"})
	if err != nil {
		return fmt.Errorf("getting deleted operations for compact: %w", err)
	}

	for _, deleteOp := range deletedOps {
		finalState, err := r.GetFileState(ctx, deleteOp.FilePath)
		if err != nil {
			return fmt.Errorf("checking file state for compact: %w", err)
		}
		if finalState == nil {
			_, err := tx.ExecContext(ctx, "DELETE FROM file_operations WHERE file_path = ?", deleteOp.FilePath)
			if err != nil {
				return fmt.Errorf("deleting compacted file operations for path %s: %w", deleteOp.FilePath, err)
			}
		}
	}
	return nil
}

// Validate checks file operation registry integrity.
func (r *Registry) Validate(ctx context.Context) (*ValidationResult, error) {
	var issues []string
	repaired := []string{}

	rows, err := r.db.QueryContext(ctx, `
		SELECT operation_id, COUNT(*) as count 
		FROM file_operations 
		GROUP BY operation_id 
		HAVING count > 1
	`)
	if err != nil {
		return nil, fmt.Errorf("querying duplicate operation IDs: %w", err)
	}
	defer rows.Close()

	dupCount := 0
	for rows.Next() {
		dupCount++
	}
	if dupCount > 0 {
		issues = append(issues, fmt.Sprintf("Found %d duplicate operation IDs", dupCount))
	}

	symlinks, err := r.GetFileOperations(ctx, FileOperationFilter{OperationType: "symlink"})
	if err != nil {
		return nil, fmt.Errorf("getting symlink operations: %w", err)
	}
	for _, symlink := range symlinks {
		if symlink.TargetPath != nil && *symlink.TargetPath != "" {
			targetState, err := r.GetFileState(ctx, *symlink.TargetPath)
			if err != nil {
				return nil, fmt.Errorf("getting target state for symlink %s: %w", symlink.FilePath, err)
			}
			if targetState == nil {
				issues = append(issues, fmt.Sprintf("Symlink %s points to missing target %s", symlink.FilePath, *symlink.TargetPath))
			}
		}
	}

	return &ValidationResult{
		Valid:    len(issues) == 0,
		Issues:   issues,
		Repaired: repaired,
	}, nil
}

// RecordFileOperation writes a file operation record in a transaction block.
func (r *Registry) RecordFileOperation(ctx context.Context, tx *sql.Tx, record *FileOperationRecord) error {
	if tx == nil {
		return ErrTransactionRequired
	}

	query := `
	INSERT INTO file_operations (
		tool_name, operation_type, file_path, target_path, file_type, metadata, size_bytes, permissions, created_at, operation_id,
		content_hash, block_id, target_mode
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`

	res, err := tx.ExecContext(ctx, query,
		record.ToolName,
		record.OperationType,
		record.FilePath,
		record.TargetPath,
		record.FileType,
		record.Metadata,
		record.SizeBytes,
		record.Permissions,
		record.CreatedAt,
		record.OperationID,
		record.ContentHash,
		record.BlockID,
		record.TargetMode,
	)
	if err != nil {
		return fmt.Errorf("inserting file operation record: %w", err)
	}

	id, err := res.LastInsertId()
	if err == nil {
		record.ID = id
	}

	return nil
}

// RenameFileOperationPrefix moves a tool's operation records with a renamed path.
func (r *Registry) RenameFileOperationPrefix(ctx context.Context, tx *sql.Tx, toolName, oldPrefix, newPrefix string) error {
	if tx == nil {
		return ErrTransactionRequired
	}

	query := `UPDATE file_operations
		SET file_path = ? || SUBSTR(file_path, LENGTH(?) + 1)
		WHERE tool_name = ? AND (file_path = ? OR SUBSTR(file_path, 1, LENGTH(?) + 1) = ? || '/')`
	_, err := tx.ExecContext(ctx, query, newPrefix, oldPrefix, toolName, oldPrefix, oldPrefix, oldPrefix)
	if err != nil {
		return fmt.Errorf("updating file operation paths: %w", err)
	}

	return nil
}

// TextEditOperation identifies a shared-file edit that carries no ownership of the file.
const TextEditOperation = "text-edit"

// ClearTextEdit retires one shared-file edit after it has been handled.
func (r *Registry) ClearTextEdit(ctx context.Context, tx *sql.Tx, id int64) error {
	if tx == nil {
		return ErrTransactionRequired
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM file_operations WHERE id = ? AND operation_type = ?", id, TextEditOperation)
	if err != nil {
		return fmt.Errorf("clearing shared file edit: %w", err)
	}
	return nil
}
