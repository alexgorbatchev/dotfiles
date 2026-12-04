package orchestrator

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/alexgorbatchev/dotfiles/pkg/registry"
)

func TestHookSharedEditsUnwindInReverse(t *testing.T) {
	orch, memFS := declFixture(t)
	ctx := context.Background()
	project := declProjectConfig()
	const tool = "editor"
	hookFS := &hookFilesystem{
		ToolMutations: orch.getTrackedFS(ctx, nil, tool, "").ForToolMutations(ctx),
		orch:          orch,
		ctx:           ctx,
		tool:          tool,
		project:       project,
	}
	shared := filepath.Join(project.Paths.HomeDir, "shared")
	const original = "header\nvalue=first\nfooter\n"
	const first = "header\nvalue=second\nfooter\n"
	const second = "header\nvalue=third\nfooter\n"
	writeDecl(t, memFS, shared, original)
	if err := hookFS.WriteTextEdit(shared, original, first); err != nil {
		t.Fatal(err)
	}
	if err := hookFS.WriteTextEdit(shared, first, second); err != nil {
		t.Fatal(err)
	}
	if state, err := orch.reg.GetFileState(ctx, shared); err != nil || state != nil {
		t.Fatalf("shared edit claimed the whole file: %+v, %v", state, err)
	}
	if err := hookFS.WriteTextEdit(shared, first, original); err == nil {
		t.Fatal("a stale edit was allowed to overwrite the current content")
	}
	writeDecl(t, memFS, shared, "# local\n"+second)
	if err := orch.removeToolArtifactsKeepingReceipt(ctx, tool, project); err != nil {
		t.Fatal(err)
	}
	if got := readDecl(t, memFS, shared); got != "# local\n"+original {
		t.Fatalf("unexpected content after undo: %q", got)
	}
	ops, err := orch.reg.GetFileOperations(ctx, registry.FileOperationFilter{OperationType: registry.TextEditOperation})
	if err != nil || len(ops) != 0 {
		t.Fatalf("completed edits still in registry: %v, %v", ops, err)
	}
}

func TestHookSharedEditPreservesConflicts(t *testing.T) {
	orch, memFS := declFixture(t)
	ctx := context.Background()
	project := declProjectConfig()
	const tool = "editor"
	hookFS := &hookFilesystem{
		ToolMutations: orch.getTrackedFS(ctx, nil, tool, "").ForToolMutations(ctx),
		orch:          orch,
		ctx:           ctx,
		tool:          tool,
		project:       project,
	}
	shared := filepath.Join(project.Paths.HomeDir, "shared")
	const original = "header\nvalue=before\nfooter\n"
	const updated = "header\nvalue=after\nfooter\n"
	const userEdit = "header\nvalue=personal\nfooter\n"
	writeDecl(t, memFS, shared, original)
	if err := hookFS.WriteTextEdit(shared, original, updated); err != nil {
		t.Fatal(err)
	}
	writeDecl(t, memFS, shared, userEdit)
	if err := orch.removeToolArtifactsKeepingReceipt(ctx, tool, project); err != nil {
		t.Fatal(err)
	}
	if got := readDecl(t, memFS, shared); got != userEdit {
		t.Fatalf("undo changed the user's edit: %q", got)
	}
}
