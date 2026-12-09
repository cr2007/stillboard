package main

import (
	"bytes"
	"flag"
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
	t.Setenv("TUIOS_SOCKET", filepath.Join(t.TempDir(), "none", "none.sock")) // a missing folder: no daemon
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

var update = flag.Bool("update", false, "write the golden PNG file")

// The release checks run the installed binary with these flags and compare its PNG with this golden.
func TestRenderFixtureGolden(t *testing.T) {
	out := filepath.Join(t.TempDir(), "x.png")
	agentsFile := filepath.Join("..", "..", "board", "testdata", "agents.json")
	var buf bytes.Buffer
	if got := render([]string{"-o", out, "-agents", agentsFile, "-at", "2026-12-07T14:32:00Z"}, &buf); got != 0 {
		t.Fatalf("exit = %d: %s", got, buf.String())
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "render-800x480.png")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from the render output (run with -update after a wanted change)", golden)
	}
}

func TestRenderBadFixture(t *testing.T) {
	out := filepath.Join(t.TempDir(), "x.png")
	for _, c := range []struct {
		args []string
		want int
	}{
		{[]string{"-o", out, "-at", "yesterday"}, 2},
		{[]string{"-o", out, "-agents", filepath.Join(t.TempDir(), "none.json")}, 1},
	} {
		var buf bytes.Buffer
		if got := render(c.args, &buf); got != c.want {
			t.Errorf("%v: exit = %d, want %d (%s)", c.args, got, c.want, buf.String())
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("file was written")
	}
}
