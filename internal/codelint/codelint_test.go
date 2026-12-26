package codelint

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const (
	docLines = 3  // the most lines of a function doc
	longFunc = 40 // a function of more lines needs step labels
)

var (
	stepLabel = regexp.MustCompile(`^// Step ([0-9]+)(?:\.([0-9]+))?: \S`)
	stepWord  = regexp.MustCompile(`^//\s*[Ss]tep\s*[0-9]`)
	textExt   = map[string]bool{".go": true, ".ts": true, ".css": true, ".html": true, ".md": true, ".yml": true,
		".yaml": true, ".sh": true, ".ps1": true, ".json": true, ".tla": true, ".cfg": true, ".py": true, ".toml": true}
)

// tracked gives the files that git tracks, as paths from the repo root. It skips the test when git is missing.
func tracked(t *testing.T) (string, []string) {
	t.Helper()
	root, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Skip("no git:", err)
	}
	dir := strings.TrimSpace(string(root))
	out, err := exec.Command("git", "-C", dir, "ls-files", "-z").Output()
	if err != nil {
		t.Fatal(err)
	}
	return dir, strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

// TestDocs checks the app code: a doc on each function but init and on each exported type, const and var, a function
// doc that starts with the name and has at most docLines lines, and step labels in order.
func TestDocs(t *testing.T) {
	dir, files := tracked(t)
	for _, f := range files {
		if !strings.HasSuffix(f, ".go") || strings.HasSuffix(f, "_test.go") || strings.Contains(f, "testdata/") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, filepath.Join(dir, f), nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		if ast.IsGenerated(file) {
			continue
		}
		for _, d := range file.Decls {
			if gd, ok := d.(*ast.GenDecl); ok {
				checkDeclDocs(t, fmt.Sprintf("%s:%d", f, fset.Position(gd.Pos()).Line), gd)
				continue
			}
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			at := fmt.Sprintf("%s:%d %s", f, fset.Position(fd.Pos()).Line, fd.Name.Name)
			lines := fset.Position(fd.End()).Line - fset.Position(fd.Pos()).Line + 1
			checkDoc(t, at, fd)
			checkSteps(t, at, file, fd, lines)
		}
	}
}

// checkDeclDocs reports an exported type, const or var of gd with no comment. The doc of a block counts.
func checkDeclDocs(t *testing.T, at string, gd *ast.GenDecl) {
	t.Helper()
	if gd.Doc != nil {
		return
	}
	for _, spec := range gd.Specs {
		var names []*ast.Ident
		var doc, line *ast.CommentGroup
		switch s := spec.(type) {
		case *ast.TypeSpec:
			names, doc, line = []*ast.Ident{s.Name}, s.Doc, s.Comment
		case *ast.ValueSpec:
			names, doc, line = s.Names, s.Doc, s.Comment
		}
		for _, n := range names {
			undocumented := doc == nil && line == nil
			if n.IsExported() && undocumented {
				t.Errorf("%s %s: no doc", at, n.Name)
			}
		}
	}
}

// checkDoc reports a missing, misnamed or long doc of fd.
func checkDoc(t *testing.T, at string, fd *ast.FuncDecl) {
	t.Helper()
	switch {
	case fd.Doc == nil:
		if fd.Name.Name != "init" {
			t.Errorf("%s: no doc; write 1 to %d lines that start with %q", at, docLines, fd.Name.Name)
		}
	case !strings.HasPrefix(fd.Doc.Text(), fd.Name.Name+" "):
		t.Errorf("%s: the doc does not start with %q", at, fd.Name.Name+" ")
	case len(fd.Doc.List) > docLines:
		t.Errorf("%s: the doc has %d lines; keep it to %d and put the detail in the code or docs/", at, len(fd.Doc.List), docLines)
	}
}

// checkSteps reports a malformed step label, labels out of order, and a long function with no labels.
func checkSteps(t *testing.T, at string, file *ast.File, fd *ast.FuncDecl, lines int) {
	t.Helper()
	major, minor, n := 0, 0, 0
	for _, cg := range file.Comments {
		if cg.Pos() < fd.Body.Lbrace || cg.End() > fd.Body.Rbrace {
			continue
		}
		for _, c := range cg.List {
			m := stepLabel.FindStringSubmatch(c.Text)
			if m == nil {
				if stepWord.MatchString(c.Text) {
					t.Errorf("%s: %q is not a step label; write \"// Step N: text\" or \"// Step N.M: text\"", at, c.Text)
				}
				continue
			}
			n++
			a, _ := strconv.Atoi(m[1])
			b := 0
			if m[2] != "" {
				b, _ = strconv.Atoi(m[2])
			}
			switch {
			case b == 0 && a == major+1:
				major, minor = a, 0
			case b > 0 && a == major && b == minor+1:
				minor = b
			default:
				t.Errorf("%s: step %s comes after step %d.%d", at, strings.TrimPrefix(m[0][:strings.Index(m[0], ":")], "// Step "), major, minor)
			}
		}
	}
	if lines > longFunc && n == 0 {
		t.Errorf("%s: %d lines and no step labels; mark its phases with \"// Step N: text\"", at, lines)
	}
}

// TestNoDashOrEmoji checks that the tracked text files have no em dash, no en dash and no emoji. Test data and the
// font licences are exempt: they hold input text and third-party text.
func TestNoDashOrEmoji(t *testing.T) {
	dir, files := tracked(t)
	for _, f := range files {
		if !textExt[filepath.Ext(f)] || strings.Contains(f, "testdata/") || strings.HasPrefix(f, "fonts/LICENSES/") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range bytes.Split(b, []byte("\n")) {
			for _, r := range string(line) {
				if r == '\u2013' || r == '\u2014' || isEmoji(r) {
					t.Errorf("%s:%d: U+%04X; use plain text", f, i+1, r)
					break
				}
			}
		}
	}
}

// isEmoji reports whether r is in the emoji and pictograph blocks.
func isEmoji(r rune) bool {
	return r >= 0x1F000 && r <= 0x1FAFF || r >= 0x2600 && r <= 0x27BF || r >= 0x2B00 && r <= 0x2BFF
}
