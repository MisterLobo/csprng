package provisional

// Test helper: read this package's own import set so
// TestEphemeralStoreOutsideAnchorSchema can prove the ADR-025 §7
// exclusion structurally (no bun, no models, no db ⇒ no durable
// table ⇒ nothing for the anchor schema test to reflect on).

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
)

// packageImports returns every import path declared by the .go files
// of this package (the directory the test binary was compiled from).
func packageImports() ([]string, error) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		return nil, errNoCaller
	}
	dir := filepath.Dir(thisFile)
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, nil, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, imp := range file.Imports {
				path := imp.Path.Value
				if len(path) >= 2 {
					path = path[1 : len(path)-1]
				}
				if !seen[path] {
					seen[path] = true
					out = append(out, path)
				}
			}
		}
	}
	return out, nil
}

var errNoCaller = errNoCallerImpl{}

type errNoCallerImpl struct{}

func (errNoCallerImpl) Error() string { return "runtime.Caller unavailable" }
