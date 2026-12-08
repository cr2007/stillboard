package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/views"
)

// The program has every view: the imports of main register the data views.
func TestBuiltViews(t *testing.T) {
	if got := views.Built(); !slices.Equal(got, config.ViewNames) {
		t.Fatalf("built %v, want %v", got, config.ViewNames)
	}
}

func TestRenderNeedsOut(t *testing.T) {
	var buf bytes.Buffer
	if got := render(nil, &buf); got != 2 {
		t.Fatalf("exit = %d, want 2", got)
	}
	if !strings.Contains(buf.String(), "-o FILE.png is needed") {
		t.Fatalf("stderr = %q", buf.String())
	}
}

func TestRenderBadSize(t *testing.T) {
	var buf bytes.Buffer
	if got := render([]string{"-o", "x.png", "-w", "50"}, &buf); got != 2 {
		t.Fatalf("exit = %d, want 2", got)
	}
	if !strings.Contains(buf.String(), "100 to 4000") {
		t.Fatalf("stderr = %q", buf.String())
	}
}

func TestRenderNoTuios(t *testing.T) {
	t.Setenv("TUIOS_SOCKET", filepath.Join(t.TempDir(), "none.sock"))
	out := filepath.Join(t.TempDir(), "x.png")
	var buf bytes.Buffer
	if got := render([]string{"-o", out}, &buf); got != 1 {
		t.Fatalf("exit = %d, want 1", got)
	}
	if !strings.Contains(buf.String(), "tuios is not running") {
		t.Fatalf("stderr = %q", buf.String())
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("file was written")
	}
}

func TestRenderExtraArg(t *testing.T) {
	var buf bytes.Buffer
	if got := render([]string{"-o", "x.png", "junk"}, &buf); got != 2 {
		t.Fatalf("exit = %d, want 2", got)
	}
	if !strings.Contains(buf.String(), "render: unexpected argument junk") {
		t.Fatalf("stderr = %q", buf.String())
	}
}
