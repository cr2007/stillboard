//go:build linux && !runchild

package app

// Tests of [Run]. Each case is a child process: this package built with the tag runchild against a copy of MyGo
// that has testdata/mygo_fake.go.txt, the fake backend (see [fakeMyGo]). run_child_test.go has the cases.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// hupSink takes the SIGHUP that the test process catches.
var hupSink = make(chan os.Signal, 1)

var (
	childOnce sync.Once
	childDir  string // the folder of the child binary
	childErr  error
)

// TestMain removes the child binary after the tests.
func TestMain(m *testing.M) {
	code := m.Run()
	if childDir != "" {
		_ = os.RemoveAll(childDir)
	}
	os.Exit(code)
}

// childBinary builds the child binary once and gives its path.
func childBinary(t *testing.T) string {
	t.Helper()
	childOnce.Do(func() {
		childDir, childErr = os.MkdirTemp("", "stillboard-run-test")
		if childErr != nil {
			return
		}
		work, err := fakeMyGo(childDir)
		if err != nil {
			childErr = err
			return
		}
		cmd := exec.Command("go", "test", "-c", "-tags", "runchild", "-o", filepath.Join(childDir, "child"), ".")
		cmd.Env = append(os.Environ(), "GOWORK="+work)
		b, err := cmd.CombinedOutput()
		if err != nil {
			childErr = fmt.Errorf("build of the child: %v\n%s", err, b)
		}
	})
	if childErr != nil {
		t.Fatal(childErr)
	}
	return filepath.Join(childDir, "child")
}

// output is what a child writes. It is safe to read while the child runs.
type output struct {
	mu sync.Mutex
	b  bytes.Buffer
}

// Write adds what the child wrote.
func (o *output) Write(p []byte) (int, error) { o.mu.Lock(); defer o.mu.Unlock(); return o.b.Write(p) }

// String gives all that the child wrote.
func (o *output) String() string { o.mu.Lock(); defer o.mu.Unlock(); return o.b.String() }

// waitFor waits up to 20 s until the child writes text, else it fails t. A test signals the child only after an
// event: a slow runner (emulated linux arm) takes seconds to start the app.
func (o *output) waitFor(t *testing.T, text string) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !strings.Contains(o.String(), text); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no %q in the output after 20 s:\n%s", text, o.String())
		}
	}
}

// proc is a child that runs one case.
type proc struct {
	cmd *exec.Cmd
	out *output
	env []string
}

// start runs a case in its own folders. env adds variables; a later one wins.
func start(t *testing.T, name string, env ...string) *proc {
	t.Helper()
	return startIn(t, childBinary(t), name, append(freshEnv(t), env...), nil)
}

// freshEnv gives the variables for an app with its own config, cache and runtime folders.
func freshEnv(t *testing.T) []string {
	t.Helper()
	dir := t.TempDir()
	run := filepath.Join(dir, "run")
	if err := os.Mkdir(run, 0o700); err != nil {
		t.Fatal(err)
	}
	return append(os.Environ(), "XDG_RUNTIME_DIR="+run, "XDG_CACHE_HOME="+filepath.Join(dir, "cache"),
		"XDG_CONFIG_HOME="+filepath.Join(dir, "config"), "XDG_STATE_HOME="+filepath.Join(dir, "state"),
		"XDG_DATA_HOME="+filepath.Join(dir, "data"), "HOME="+dir, "TUIOS_SOCKET="+filepath.Join(dir, "none.sock"),
		"APPIMAGE=", "APPDIR=", "DBUS_SYSTEM_BUS_ADDRESS=unix:path="+filepath.Join(dir, "nobus"),
		"WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1")
}

// startIn runs a case with the exact environment env. argv replaces the command when it is not nil.
func startIn(t *testing.T, bin, name string, env, argv []string) *proc {
	t.Helper()
	// TestQuitOnHangup ignores SIGHUP in this process, and a child would inherit that: Notify makes the signal caught again
	signal.Notify(hupSink, syscall.SIGHUP)
	cmd := exec.Command(bin, "-test.run=^$")
	if argv != nil {
		cmd = exec.Command(argv[0], argv[1:]...)
	}
	cmd.Env = append(append([]string(nil), env...), "SB_CASE="+name)
	out := &output{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &proc{cmd: cmd, out: out, env: env}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return p
}

// again starts another case of the same app: the same folders and runtime folder.
func (p *proc) again(t *testing.T, name string, drop string) *proc {
	var env []string
	for _, e := range p.env {
		if drop == "" || !strings.HasPrefix(e, drop) {
			env = append(env, e)
		}
	}
	return startIn(t, childBinary(t), name, env, nil)
}

// wait gives the exit code and the output when the child ends.
func (p *proc) wait(t *testing.T) (int, string) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- p.cmd.Wait() }()
	select {
	case err := <-done:
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), p.out.String()
		}
		return 0, p.out.String()
	case <-time.After(30 * time.Second):
		_ = p.cmd.Process.Kill()
		<-done
		t.Error("the child did not end")
		return -1, p.out.String()
	}
}

// want checks that the output has each text of has, and none of hasNot.
func want(t *testing.T, out string, has []string, hasNot ...string) {
	t.Helper()
	for _, w := range has {
		if !strings.Contains(out, w) {
			t.Errorf("no %q in the output:\n%s", w, out)
		}
	}
	for _, w := range hasNot {
		if strings.Contains(out, w) {
			t.Errorf("%q is in the output:\n%s", w, out)
		}
	}
}

// A quit waits for the stop frame, then says ok to the watchdog. Quit signals do the same.
func TestRunQuits(t *testing.T) {
	t.Parallel()
	t.Run("tray", func(t *testing.T) {
		t.Parallel()
		code, out := start(t, "quit").wait(t)
		want(t, out, []string{"Run returned 0, sends 2", `WATCHDOG pipe ended with "ok"`,
			"after Quit: visible true closed false", "close while stopping closes: false"})
		if code != 0 {
			t.Errorf("exit %d", code)
		}
	})
	for name, sig := range map[string]syscall.Signal{"TERM": syscall.SIGTERM, "INT": syscall.SIGINT, "HUP": syscall.SIGHUP} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := start(t, "idle")
			p.out.waitFor(t, "APP READY")
			_ = p.cmd.Process.Signal(sig)
			code, out := p.wait(t)
			want(t, out, []string{"Run returned 0", `WATCHDOG pipe ended with "ok"`})
			if code != 0 {
				t.Errorf("exit %d", code)
			}
		})
	}
}

// A hung send at the quit ends the app after stopWait with exit 1 and no ok.
func TestRunStopTimeout(t *testing.T) {
	t.Parallel()
	code, out := start(t, "stopwait").wait(t)
	want(t, out, []string{"gave up the stop frame after 4 s", `WATCHDOG pipe ended with ""`}, "Run returned")
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
}

// A second start shows the window of the first.
func TestRunSecondStartShowsWindow(t *testing.T) {
	t.Parallel()
	p := start(t, "close")
	p.out.waitFor(t, "after close:")
	second := p.again(t, "idle", "")
	code2, _ := second.wait(t)
	_, out := p.wait(t)
	want(t, out, []string{"close while running closes: false", "after close: visible false closed false",
		"after second start: visible true closed false"})
	if code2 != 0 {
		t.Errorf("the second start gave exit %d", code2)
	}
}

// A second start while the app stops starts it again after the stop frame, also when the stop frame hangs.
func TestRunSecondStartWhileStopping(t *testing.T) {
	t.Parallel()
	for c, pipe := range map[string]string{"slowstop": `"ok"`, "stopwait": `""`} { // a hung stop frame goes to the watchdog
		t.Run(c, func(t *testing.T) {
			t.Parallel()
			gen := filepath.Join(t.TempDir(), "gen")
			p := start(t, c, "SB_GEN="+gen)
			p.out.waitFor(t, "APP STOPPING")
			second := p.again(t, "second", "SB_GEN=")
			_, _ = second.wait(t)
			_, out := p.wait(t)
			want(t, out, []string{"RELAUNCHED", "WATCHDOG pipe ended with " + pipe})
		})
	}
}

// An instance lock that another copy holds gives a dialog and exit 1 at once. Only the watchdog gets the wait.
func TestRunLockBusy(t *testing.T) {
	t.Parallel()
	childBinary(t) // the build is not part of the wait
	begin := time.Now()
	code, out := start(t, "lockbusy").wait(t)
	want(t, out, []string{"dialog: stillboard is already running"})
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if d := time.Since(begin); d > 8*time.Second { // lockWait is 10 s in the child
		t.Errorf("the start waited %v for a lock that no watchdog holds", d)
	}
}

// A blocked sandbox gives a dialog and exit 1. A fake bwrap in PATH refuses the namespace.
func TestRunSandboxDialog(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	script := "#!/bin/sh\necho 'setting up uid map: Permission denied' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "bwrap"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	code, out := start(t, "idle", "PATH="+bin+":"+os.Getenv("PATH"), "WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=").wait(t)
	want(t, out, []string{"dialog: WebKitGTK cannot start its sandbox"})
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
}

// The cases that need only their output. Each comment names the fault that the case catches.
func TestRunCases(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		want []string
	}{
		{"tray", []string{`tray ["stillboard" "" "Show window"`, "enabled false"}}, // the menu names the app (28f8aa3)
		// the Go side of the window keeps to its page
		{"navigate", []string{"own page agrees: true", "other site agrees: false", "new window opens: false"}},
		// an agent that starts to need the person changes the tray
		{"trayneeds", []string{`tray working: picture true tip "stillboard: AI agents work" menu "stillboard: AI agents work"`,
			`tray needs: picture true tip "stillboard: an AI agent needs you" menu "stillboard: an AI agent needs you"`}},
		{"loopdead", []string{"status link failed", `tray tip "stillboard: no display"`}}, // an error that ends the loop shows
		// MyGo ends the process when the event loop goes on after a quit: the watchdog must have its ok by then
		{"stuckloop", []string{`WATCHDOG pipe ended with "ok"`}},
		// a save of the theme does not hold the service mutex while the main thread changes the theme
		{"deadlock", []string{"NO DEADLOCK"}},
		{"themeedit", []string{"theme after the hand edit: dark"}},  // a hand edit of app.theme shows
		{"pagecrash", []string{"page loads after the crash: true"}}, // a dead page process loads again
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, out := start(t, c.name).wait(t)
			want(t, out, c.want)
		})
	}
}

// Run makes the folders private and the runtime folder.
func TestRunFolders(t *testing.T) {
	t.Parallel()
	_, out := start(t, "folders", "XDG_RUNTIME_DIR=").wait(t)
	want(t, out, []string{"mode stillboard -rwx------", "mode crash.log -rw-------"})
	dir := fmt.Sprintf("/run/user/%d", os.Getuid())
	if fi, err := os.Stat(dir); err == nil && fi.IsDir() && fi.Mode().Perm() == 0o700 {
		want(t, out, []string{fmt.Sprintf("runtime dir %q", dir)})
	}
}

// A SIGHUP that nohup ignores does not quit the app.
func TestRunNohup(t *testing.T) {
	t.Parallel()
	bin := childBinary(t)
	p := startIn(t, bin, "idle", freshEnv(t), []string{"sh", "-c", `trap "" HUP; exec "$0" -test.run='^$'`, bin})
	p.out.waitFor(t, "APP READY")
	_ = p.cmd.Process.Signal(syscall.SIGHUP)
	time.Sleep(time.Second)
	var ws syscall.WaitStatus
	if pid, _ := syscall.Wait4(p.cmd.Process.Pid, &ws, syscall.WNOHANG, nil); pid != 0 {
		t.Fatalf("the app quit at SIGHUP: %v", ws)
	}
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	code, out := p.wait(t)
	if code != 0 {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// fakeMyGo makes a go.work in dir that replaces MyGo with a copy that has the fake backend of
// testdata/mygo_fake.go.txt, and gives its path. The copy is a folder of links to the module files: Go refuses an
// overlay in the module cache.
func fakeMyGo(dir string) (string, error) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/egoist/mygo").Output()
	if err != nil {
		return "", err
	}
	src, copyDir := strings.TrimSpace(string(out)), filepath.Join(dir, "mygo")
	if err := os.Mkdir(copyDir, 0o700); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if err := os.Symlink(filepath.Join(src, e.Name()), filepath.Join(copyDir, e.Name())); err != nil {
			return "", err
		}
	}
	fake, err := os.ReadFile(filepath.Join("testdata", "mygo_fake.go.txt"))
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(copyDir, "zz_fake.go"), fake, 0o600); err != nil {
		return "", err
	}
	root, err := filepath.Abs("..")
	if err != nil {
		return "", err
	}
	work := filepath.Join(dir, "go.work")
	text := fmt.Sprintf("go %s\nuse %q\nreplace github.com/egoist/mygo => %q\n", strings.TrimPrefix(runtime.Version(), "go"), root, copyDir)
	return work, os.WriteFile(work, []byte(text), 0o600)
}

// A closed reader of stderr (a tee that ended, a parent that died) must not kill the app at its next log line.
func TestRunBrokenStderr(t *testing.T) {
	t.Parallel()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(childBinary(t), "-test.run=^$")
	cmd.Env = append(freshEnv(t), "SB_CASE=idle")
	out := &output{}
	cmd.Stdout, cmd.Stderr = out, w
	r.Close() // the reader ends before the first log line of the app
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	w.Close()
	out.waitFor(t, "APP READY")
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); err != nil {
		t.Errorf("the app ended with %v", err)
	}
}

// A start just after a crash waits for the watchdog, which holds the instance lock while it sends, and then runs.
func TestRunStartAfterCrash(t *testing.T) {
	t.Parallel()
	release := filepath.Join(t.TempDir(), "release")
	p := start(t, "idle", "SB_WATCHDOG_HOLDS="+release) // the watchdog holds the lock until release exists
	p.out.waitFor(t, "APP READY")
	_ = p.cmd.Process.Kill()
	p.out.waitFor(t, "WATCHDOG holds the lock: <nil>")
	second := p.again(t, "second", "")
	second.out.waitFor(t, "the crash watchdog has the instance lock")
	time.Sleep(time.Second) // the start must wait on: the lock stays held
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := second.wait(t)
	want(t, out, []string{"the crash watchdog has the instance lock", "second start runs"}, "already running")
	if code != 0 {
		t.Errorf("exit %d", code)
	}
	_, _ = p.wait(t)
}
