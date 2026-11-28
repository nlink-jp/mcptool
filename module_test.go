package mcptool

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// ADR-031 §1: the conventions module depends on the standard library,
// nlink-jp/mcp and nlink-jp/pathguard only.
func TestTheModuleRequiresOnlyMCPAndPathguard(t *testing.T) {
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"github.com/nlink-jp/mcp": true, "github.com/nlink-jp/pathguard": true}
	inBlock := false
	for _, line := range strings.Split(string(b), "\n") {
		l := strings.TrimSpace(line)
		switch {
		case l == "require (":
			inBlock = true
			continue
		case inBlock && l == ")":
			inBlock = false
			continue
		case strings.HasPrefix(l, "require "):
			l = strings.TrimSpace(strings.TrimPrefix(l, "require "))
		case !inBlock:
			continue
		}
		if l == "" || strings.HasPrefix(l, "//") {
			continue
		}
		if mod := strings.Fields(l)[0]; !allowed[mod] {
			t.Errorf("go.mod requires %s", mod)
		}
	}
}

// Design §1: everything the module writes goes through internal/jsonw, which
// keeps HTML characters. The check reads the syntax tree: it resolves the
// name encoding/json is imported under and refuses its Marshal,
// MarshalIndent and NewEncoder, and refuses encoding/json/v2 and jsontext.
func TestOnlyTheEncoderWritesJSON(t *testing.T) {
	refused := map[string]bool{"Marshal": true, "MarshalIndent": true, "NewEncoder": true}
	var files []string
	err := filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (path == "internal/jsonw" || strings.HasPrefix(d.Name(), ".") && path != ".") {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, f, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]bool{}
		for _, imp := range file.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			switch {
			case path == "encoding/json":
				name := "json"
				if imp.Name != nil {
					name = imp.Name.Name
				}
				names[name] = true
			case path == "encoding/json/v2" || strings.HasPrefix(path, "encoding/json/jsontext"):
				t.Errorf("%s imports %s; the module writes through internal/jsonw", f, path)
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && names[id.Name] && refused[sel.Sel.Name] {
				t.Errorf("%s: %s.%s writes JSON outside internal/jsonw", fset.Position(sel.Pos()), id.Name, sel.Sel.Name)
			}
			return true
		})
	}
}
