package display

import (
	"os"
	"path/filepath"
	"testing"
)

// Class: a cached display.json that the app trusts (see docs/bug-classes.md).
// Rule: LoadSize takes any file and gives DefaultSize or a monochrome size of 1 to 4000 px with a rotation of 0, 90,
// 180 or 270; a size that it gives saves and loads back the same.

func FuzzLoadSize(f *testing.F) {
	f.Add([]byte(`{"width":800,"height":480,"rotation":0,"color_scheme":0}`))
	f.Add([]byte(`{"width":0,"height":-5,"rotation":45}`))                     // 77c2914: out of range
	f.Add([]byte(`{"width":99999999,"height":480,"rotation":0}`))              // 77c2914
	f.Add([]byte(`{"width":400,"height":300,"rotation":90,"color_scheme":1}`)) // fd83dc6: a colour scheme
	f.Add([]byte(`{"width":296,"height":128,"rotation":270,"buttons":true}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		dir := t.TempDir()
		p := filepath.Join(dir, "display.json")
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		s := LoadSize(p)
		if s == DefaultSize {
			return
		}
		if s.Width < 1 || s.Width > 4000 || s.Height < 1 || s.Height > 4000 || s.Rotation%90 != 0 || s.Rotation < 0 || s.Rotation >= 360 || s.Scheme != 0 {
			t.Fatalf("LoadSize(%q) = %+v", b, s)
		}
		q := filepath.Join(dir, "again.json")
		if err := SaveSize(q, s, 0, 0); err != nil || LoadSize(q) != s {
			t.Fatalf("LoadSize(%q) = %+v; saved and loaded: %+v, %v", b, s, LoadSize(q), err)
		}
	})
}
