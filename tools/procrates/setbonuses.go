package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// SetBonus says whether the sim implements one bonus of a registered item set.
type SetBonus struct {
	Name        string `json:"name"`
	AltName     string `json:"altName,omitempty"`
	Pieces      int32  `json:"pieces"`
	Implemented bool   `json:"implemented"`
}

type setVar struct {
	dir, name string
}

// parsedBonus is a bonus as the code registers it: its set's variable, and whether its function is empty.
type parsedBonus struct {
	SetBonus
	v     setVar
	empty bool
}

// scanSim reads the sim's Go code (tests left out) for two things.
//
// Set bonuses: every core.NewItemSet. A bonus counts as implemented when its function does something
// (other than report a proc rate), or when code elsewhere checks HasSetBonus(set, pieces): many
// bonuses live in the spell they change, behind an empty function.
//
// IDs: every integer literal from 1000 up, so an item that class code handles by ID (a relic in a
// constant, say) doesn't count as unimplemented.
//
// Selectors: every name read as x.Name, so a talent the code never reads (x.Talents.Name, or through
// a local copy of the talents) shows as unimplemented.
func scanSim(simDir string) ([]SetBonus, []int32, map[string]bool, error) {
	var bonuses []parsedBonus
	checked := map[setVar]map[int32]bool{} // HasSetBonus(set, pieces) calls, by set variable.
	ids := map[int32]bool{}
	selectors := map[string]bool{}
	fset := token.NewFileSet()

	err := filepath.WalkDir(simDir, func(path string, d fs.DirEntry, err error) error {
		// Tests and generated protobuf code (which touches every field) left out.
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, ".pb.go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		dir := filepath.Dir(path)

		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				if id, ok := intLit(n); ok && id >= 1000 {
					ids[id] = true
				}
			case *ast.ValueSpec:
				for i, value := range n.Values {
					if i < len(n.Names) {
						bonuses = append(bonuses, readSet(setVar{dir, n.Names[i].Name}, value)...)
					}
				}
			case *ast.SelectorExpr:
				selectors[n.Sel.Name] = true
			case *ast.CallExpr:
				sel, ok := n.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "HasSetBonus" || len(n.Args) != 2 {
					return true
				}
				pieces, ok := intLit(n.Args[1])
				if !ok {
					return true
				}
				var v setVar
				switch arg := n.Args[0].(type) {
				case *ast.Ident:
					v = setVar{dir, arg.Name}
				case *ast.SelectorExpr:
					v = setVar{"", arg.Sel.Name} // pkg.Set: matched by name alone
				default:
					return true
				}
				if checked[v] == nil {
					checked[v] = map[int32]bool{}
				}
				checked[v][pieces] = true
			}
			return true
		})
		return nil
	})
	if err != nil {
		return nil, nil, nil, err
	}

	out := make([]SetBonus, 0, len(bonuses))
	for _, b := range bonuses {
		b.Implemented = !b.empty || checked[b.v][b.Pieces] || checked[setVar{"", b.v.name}][b.Pieces]
		out = append(out, b.SetBonus)
	}
	slices.SortFunc(out, func(a, b SetBonus) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return int(a.Pieces - b.Pieces)
	})
	idList := make([]int32, 0, len(ids))
	for id := range ids {
		idList = append(idList, id)
	}
	slices.Sort(idList)
	return out, idList, selectors, nil
}

// readSet returns the bonuses of `core.NewItemSet(core.ItemSet{...})`, or none for anything else.
func readSet(v setVar, value ast.Expr) []parsedBonus {
	call, ok := value.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return nil
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); !ok || sel.Sel.Name != "NewItemSet" {
		return nil
	}
	lit, ok := call.Args[0].(*ast.CompositeLit)
	if !ok {
		return nil
	}
	var name, alt string
	var bonusMap *ast.CompositeLit
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, _ := kv.Key.(*ast.Ident)
		if key == nil {
			continue
		}
		switch key.Name {
		case "Name":
			name = strLit(kv.Value)
		case "AlternativeName":
			alt = strLit(kv.Value)
		case "Bonuses":
			bonusMap, _ = kv.Value.(*ast.CompositeLit)
		}
	}
	if name == "" || bonusMap == nil {
		return nil
	}
	var out []parsedBonus
	for _, elt := range bonusMap.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		pieces, ok := intLit(kv.Key)
		if !ok {
			continue
		}
		empty := false
		if fn, ok := kv.Value.(*ast.FuncLit); ok {
			empty = !doesSomething(fn.Body)
		}
		out = append(out, parsedBonus{SetBonus{Name: name, AltName: alt, Pieces: pieces}, v, empty})
	}
	return out
}

// doesSomething reports whether a bonus function has a statement other than a core.RecordProcRate call.
func doesSomething(body *ast.BlockStmt) bool {
	for _, stmt := range body.List {
		if expr, ok := stmt.(*ast.ExprStmt); ok {
			if call, ok := expr.X.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "RecordProcRate" {
					continue
				}
			}
		}
		return true
	}
	return false
}

func intLit(e ast.Expr) (int32, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.INT {
		return 0, false
	}
	n, err := strconv.Atoi(lit.Value)
	return int32(n), err == nil
}

func strLit(e ast.Expr) string {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}
	return s
}
