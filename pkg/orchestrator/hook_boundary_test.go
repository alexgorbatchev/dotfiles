package orchestrator

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestTrackedHookBoundary is also run by the lint target.
func TestTrackedHookBoundary(t *testing.T) {
	if err := checkHooks(filepath.Join("..", "..")); err != nil {
		t.Fatal(err)
	}
}

func checkHooks(repo string) error {
	fset := token.NewFileSet()
	for _, root := range []string{"cmd", "pkg"} {
		if err := filepath.WalkDir(filepath.Join(repo, root), func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			relative, err := filepath.Rel(repo, path)
			if err != nil {
				return err
			}
			return checkHookEntry(fset, file, filepath.ToSlash(relative))
		}); err != nil {
			return err
		}
	}
	return nil
}

func checkHookEntry(fset *token.FileSet, file *ast.File, path string) error {
	const vmPackage = "github.com/alexgorbatchev/dotfiles/pkg/vm"
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil || importPath != vmPackage {
			continue
		}
		alias := "vm"
		if spec.Name != nil {
			alias = spec.Name.Name
			if alias == "." {
				return fmt.Errorf("%s: use a named import for the VM package", fset.Position(spec.Pos()))
			}
		}
		calls := make(map[*ast.SelectorExpr]bool)
		for node := range ast.Preorder(file) {
			if call, ok := node.(*ast.CallExpr); ok {
				if selector, ok := call.Fun.(*ast.SelectorExpr); ok && path == "pkg/orchestrator/hook_files.go" {
					calls[selector] = passesTrackedHookFilesystem(call)
				}
			}
			expr, ok := node.(*ast.SelectorExpr)
			if !ok || expr.Sel.Name != "RunHook" {
				continue
			}
			if id, ok := expr.X.(*ast.Ident); ok && id.Name == alias && id.Obj == nil && !calls[expr] {
				return fmt.Errorf("%s: use the tracked filesystem at the orchestrator lifecycle hook entry point", fset.Position(expr.Pos()))
			}
		}
	}
	return nil
}

func passesTrackedHookFilesystem(call *ast.CallExpr) bool {
	if len(call.Args) < 3 {
		return false
	}
	address, ok := call.Args[2].(*ast.UnaryExpr)
	if !ok || address.Op != token.AND {
		return false
	}
	literal, ok := address.X.(*ast.CompositeLit)
	if !ok {
		return false
	}
	typ, ok := literal.Type.(*ast.Ident)
	return ok && typ.Name == "hookFilesystem"
}

func TestHookBoundaryRejectsBypass(t *testing.T) {
	for name, path := range map[string]string{
		"outside hook entry point": "cmd/dotfiles/commands.go",
		"inside hook entry point":  "pkg/orchestrator/hook_files.go",
	} {
		t.Run(name, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, `package check
import runtime "github.com/alexgorbatchev/dotfiles/pkg/vm"
func bad() { runtime.RunHook(ctx, log, untracked, runner) }
`, 0)
			if err != nil {
				t.Fatal(err)
			}
			if err := checkHookEntry(fset, file, path); err == nil {
				t.Fatal("lint accepted an untracked hook invocation")
			}
		})
	}
}
