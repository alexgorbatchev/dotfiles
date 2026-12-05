package orchestrator

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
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
			relative = filepath.ToSlash(relative)
			if filepath.ToSlash(filepath.Dir(relative)) == "pkg/vm" {
				return checkVMHookScope(fset, file)
			}
			return checkHookEntry(fset, file, relative)
		}); err != nil {
			return err
		}
	}
	return nil
}

func checkVMHookScope(fset *token.FileSet, file *ast.File) error {
	// Check references as well as direct calls so taking a function value cannot
	// move writable bindings out of the hook entry point.
	var scopeErr error
	ast.PreorderStack(file, nil, func(node ast.Node, stack []ast.Node) bool {
		if scopeErr != nil {
			return false
		}
		id, ok := node.(*ast.Ident)
		if !ok {
			return true
		}
		switch id.Name {
		case "registerContextBindings", "registerHookShell", "invokeHookInVM":
		default:
			return true
		}
		parent := stack[len(stack)-1]
		if fn, ok := parent.(*ast.FuncDecl); ok && fn.Name == id {
			return true
		}
		if call, ok := parent.(*ast.CallExpr); ok && call.Fun == id {
			for _, ancestor := range slices.Backward(stack) {
				if fn, ok := ancestor.(*ast.FuncDecl); ok {
					if allowedVMHookCall(id.Name, fn.Name.Name, call) {
						return true
					}
					break
				}
			}
		}
		scopeErr = fmt.Errorf("%s: writable VM bindings and the shell may only be activated by a lifecycle hook", fset.Position(id.Pos()))
		return false
	})
	return scopeErr
}

func allowedVMHookCall(binding, caller string, call *ast.CallExpr) bool {
	switch binding {
	case "registerContextBindings":
		if caller == "RegisterContextBindings" && len(call.Args) == 5 {
			mode, ok := call.Args[4].(*ast.Ident)
			return ok && mode.Name == "nil"
		}
		return caller == "invokeHookInVM"
	case "registerHookShell":
		return caller == "invokeHookInVM"
	case "invokeHookInVM":
		return caller == "RunHook" || caller == "runHookInEvaluator"
	}
	return false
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

func TestVMHookScopeRejectsBypass(t *testing.T) {
	for name, source := range map[string]string{
		"resolver bindings":   "func resolver() { registerContextBindings(vm, log, fsys, home, always) }",
		"writable default":    "func RegisterContextBindings() { registerContextBindings(vm, log, fsys, home, always) }",
		"saved registration":  "var bind = registerContextBindings",
		"configuration shell": "func evaluate() { registerHookShell(ctx, vm, log, runner, env, always) }",
		"resolver hook scope": "func resolver() { invokeHookInVM(ctx, vm, source, log, fsys, runner, tool, cfg, event, hookCtx) }",
	} {
		t.Run(name, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "vm.go", "package vm\n"+source, 0)
			if err != nil {
				t.Fatal(err)
			}
			if err := checkVMHookScope(fset, file); err == nil {
				t.Fatal("lint accepted a writable binding outside hook execution")
			}
		})
	}
}
