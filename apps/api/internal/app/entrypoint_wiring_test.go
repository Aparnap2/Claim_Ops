package app

// Structural guard for KL-19. The lifecycle tests prove the constructor
// contract, but nothing in the test suite executes cmd/api or cmd/worker. This
// parses both entrypoints and fails if they stop calling the fail-closed
// constructor or stop supplying a workflow provider — the exact regression
// that left Processor.Launcher nil in production while every test passed.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

func TestEntrypointsBuildProductionProcessor(t *testing.T) {
	for _, path := range []string{"../../cmd/api/main.go", "../../cmd/worker/main.go"} {
		t.Run(path, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			var productionCall, fullCall, workflows bool
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
					switch sel.Sel.Name {
					case "BuildProductionProcessor":
						productionCall = true
					case "BuildFullProcessor":
						fullCall = true
					}
				}
				if len(call.Args) == 0 {
					return true
				}
				lit, ok := call.Args[0].(*ast.CompositeLit)
				if !ok {
					return true
				}
				for _, elt := range lit.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "Workflows" {
						workflows = true
					}
				}
				return true
			})
			if !productionCall {
				t.Fatalf("%s does not call BuildProductionProcessor: production construction can silently lose the fail-closed launcher requirement (KL-19)", path)
			}
			if fullCall {
				t.Fatalf("%s calls BuildFullProcessor directly: production must use the fail-closed constructor (KL-19)", path)
			}
			if !workflows {
				t.Fatalf("%s builds ProcessorDeps without a Workflows provider: the launcher would be nil (KL-19)", path)
			}
		})
	}
}
