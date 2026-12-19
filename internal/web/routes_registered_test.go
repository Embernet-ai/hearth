package web

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Handlers EmberOPS replaced: their routes now go to s.toOps(...) and the old methods stay as the reference the move was made from. A new entry here
// is a decision, not a fix for a failing test; a handler that is not on this list and has no route is a dropped route.
var replacedByEmberOPS = map[string]bool{
	"addCanvasEdge":     true,
	"addCanvasNode":     true,
	"adjustPart":        true,
	"createCanvas":      true,
	"deleteCanvas":      true,
	"deletePart":        true,
	"deleteSchedule":    true,
	"moveCanvasNode":    true,
	"raiseSchedule":     true,
	"recordDowntime":    true,
	"recordReading":     true,
	"removeCanvasEdge":  true,
	"removeCanvasNode":  true,
	"removeDowntime":    true,
	"removeMovement":    true,
	"restoreCanvasEdge": true,
	"restoreCanvasNode": true,
	"restoreDowntime":   true,
	"savePart":          true,
	"saveSchedule":      true,
	"setAssetFields":    true,
	"toggleSchedule":    true,
	"usePart":           true,
}

// A handler nobody refers to is a route a merge dropped: PR 344 added "Make a copy" for a document version and a later merge took its
// route out of web.go, so the button answered 404 on main. Every method with the handler signature must be referenced somewhere in the
// package, which a registration in web.go is.
func TestEveryHandlerIsReferencedSoNoRouteIsDropped(t *testing.T) {
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	handlers := map[string]string{}
	used := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv == nil || fd.Type.Params == nil || len(fd.Type.Params.List) != 2 || fd.Type.Results != nil {
				continue
			}
			if isHandlerSig(fd.Type.Params) {
				handlers[fd.Name.Name] = f
			}
		}
		ast.Inspect(af, func(n ast.Node) bool {
			if se, ok := n.(*ast.SelectorExpr); ok {
				used[se.Sel.Name] = true
			}
			return true
		})
	}
	var dropped []string
	for name, file := range handlers {
		if !used[name] && !replacedByEmberOPS[name] {
			dropped = append(dropped, file+": "+name)
		}
	}
	for name := range replacedByEmberOPS {
		if used[name] || handlers[name] == "" {
			t.Errorf("%s is on the replaced list but is %s: take it off the list", name, map[bool]string{true: "routed or called again", false: "gone"}[used[name]])
		}
	}
	sort.Strings(dropped)
	if len(dropped) > 0 {
		t.Fatalf("handlers with no route or caller (a dropped route?):\n  %s", strings.Join(dropped, "\n  "))
	}
}

func isHandlerSig(p *ast.FieldList) bool {
	w, r := exprString(p.List[0].Type), exprString(p.List[1].Type)
	return w == "http.ResponseWriter" && r == "*http.Request"
}

func exprString(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.SelectorExpr:
		return exprString(v.X) + "." + v.Sel.Name
	case *ast.Ident:
		return v.Name
	case *ast.StarExpr:
		return "*" + exprString(v.X)
	}
	return ""
}
