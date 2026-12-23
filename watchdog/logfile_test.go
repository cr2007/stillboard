package watchdog

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestChildArgs(t *testing.T) {
	if got := childArgs(""); !slices.Equal(got, []string{"watchdog"}) {
		t.Fatalf("%q", got)
	}
	if got := childArgs("/a b/x.log"); !slices.Equal(got, []string{"watchdog", "-log", "/a b/x.log"}) {
		t.Fatalf("%q", got)
	}
}

func TestParseArgs(t *testing.T) {
	if p, err := parseArgs(nil); err != nil || p != "" {
		t.Fatalf("%q %v", p, err)
	}
	if p, err := parseArgs([]string{"-log", "/x.log"}); err != nil || p != "/x.log" {
		t.Fatalf("%q %v", p, err)
	}
	if _, err := parseArgs([]string{"-bad"}); err == nil {
		t.Fatal("want an error")
	}
}

func TestOpenLogCreatesAndAppends(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "stillboard.log")
	for _, s := range []string{"one\n", "two\n"} {
		f, err := OpenLog(p)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(f, s)
		f.Close()
	}
	b, _ := os.ReadFile(p)
	st, _ := os.Stat(p)
	// Windows reports 0666 for any file.
	if string(b) != "one\ntwo\n" || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatalf("%q %v", b, st.Mode())
	}
}

func TestOpenLogStartsAgainWhenBig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.log")
	os.WriteFile(p, make([]byte, 1<<20+1), 0o600)
	f, err := OpenLog(p)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if st, _ := os.Stat(p); st.Size() != 0 {
		t.Fatalf("size %d", st.Size())
	}
}

// The app keeps its log open for days: the limit applies at each write too.
func TestOpenLogStartsAgainWhileOpen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.log")
	f, err := OpenLog(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	line := make([]byte, 1<<19)
	for i, want := range []int64{1 << 19, 1 << 20, 1 << 19} { // a file of exactly the limit stays
		if _, err := f.Write(line); err != nil {
			t.Fatal(err)
		}
		if st, _ := os.Stat(p); st.Size() != want {
			t.Fatalf("write %d: size %d, want %d", i+1, st.Size(), want)
		}
	}
}
