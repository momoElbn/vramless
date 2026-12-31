package report

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const want = `PRODUCTS SOLD
-----------------------------
Lamp                       12
A very long produ...        3
Exactly twenty chars        1
Total                      16

SPENT BY CUSTOMER
-----------------------------
Ana                    129900
Total                  129900

PARCELS BY REGION
-----------------------------
Total                       0
`

func TestPrint(t *testing.T) {
	var out strings.Builder
	Print(&out, Data{
		Products:  []Product{{"Lamp", 12}, {"A very long product name", 3}, {"Exactly twenty chars", 1}},
		Customers: []Customer{{"Ana", 129900}},
	})
	if out.String() != want {
		t.Errorf("Print wrote\n%s\nwant\n%s", &out, want)
	}
}

// TestNoCopies counts what each table copies in the code itself: its string
// literals and its calls. Comments don't count.
func TestNoCopies(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				if s, err := strconv.Unquote(n.Value); err == nil && n.Kind == token.STRING {
					if strings.Contains(s, "%8d") {
						counts["%8d"]++
					}
					if s == "..." {
						counts[`"..."`]++
					}
				}
			case *ast.CallExpr:
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Repeat" || sel.Sel.Name == "ToUpper") {
					counts["strings."+sel.Sel.Name+"("]++
				}
			}
			return true
		})
	}
	for part, most := range map[string]int{"%8d": 2, "strings.Repeat(": 1, "strings.ToUpper(": 1, `"..."`: 1} {
		if n := counts[part]; n > most {
			t.Errorf("the code has %s %d times: the tables still have copies", part, n)
		}
	}
}
