//go:build linux && !runchild

package app

// Tests of [Run]. Each case is a child process: this package built with the tag runchild and the overlay of
// testdata/mygo_fake.go.txt, which gives the fake MyGo backend. See run_child_test.go for the cases.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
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
		mod, err := fakeMyGo(childDir)
		if err != nil {
			childErr = err
			return
		}
		b, err := exec.Command("go", "test", "-c", "-tags", "runchild", "-modfile", mod, "-o",
			filepath.Join(childDir, "child"), ".").CombinedOutput()
		if err != nil {
			childErr = fmt.Errorf("build of the child: %v\n%s", err, b)
		}
	})
	if childErr != nil {
		t.Fatal(childErr)
	}
	return filepath.Join(childDir, "child")
}

// proc is a child that runs one case.
type proc struct {
	cmd *exec.Cmd
	out *bytes.Buffer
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
	out := &bytes.Buffer{}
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

func ms(n int) { time.Sleep(time.Duration(n) * time.Millisecond) }

// A quit waits for the stop frame, then says ok to the watchdog (A26, A35). Quit signals do the same.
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
			ms(2500)
			_ = p.cmd.Process.Signal(sig)
			code, out := p.wait(t)
			want(t, out, []string{"Run returned 0", `WATCHDOG pipe ended with "ok"`})
			if code != 0 {
				t.Errorf("exit %d", code)
			}
		})
	}
}

// A hung send at the quit ends the app after stopWait with exit 1 and no ok (A27, L43).
func TestRunStopTimeout(t *testing.T) {
	t.Parallel()
	code, out := start(t, "stopwait").wait(t)
	want(t, out, []string{"gave up the stop frame after 4 s", `WATCHDOG pipe ended with ""`}, "Run returned")
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
}

// A second start shows the window of the first (A30).
func TestRunSecondStartShowsWindow(t *testing.T) {
	t.Parallel()
	p := start(t, "close")
	ms(1200)
	second := p.again(t, "idle", "")
	code2, _ := second.wait(t)
	_, out := p.wait(t)
	want(t, out, []string{"close while running closes: false", "after close: visible false closed false",
		"after second start: visible true closed false"})
	if code2 != 0 {
		t.Errorf("the second start gave exit %d", code2)
	}
}

// A second start while the app stops starts it again after the stop frame, also when the stop frame hangs (A29, A30).
func TestRunSecondStartWhileStopping(t *testing.T) {
	t.Parallel()
	for _, c := range []string{"slowstop", "stopwait"} {
		t.Run(c, func(t *testing.T) {
			t.Parallel()
			gen := filepath.Join(t.TempDir(), "gen")
			p := start(t, c, "SB_GEN="+gen)
			ms(1500)
			second := p.again(t, "second", "SB_GEN=")
			_, _ = second.wait(t)
			_, out := p.wait(t)
			want(t, out, []string{"RELAUNCHED"})
		})
	}
}

// An instance lock that another copy holds gives a dialog and exit 1 at once (A32). Only the watchdog gets the wait (A31).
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

// A blocked sandbox gives a dialog and exit 1 (A42). A fake bwrap in PATH refuses the namespace.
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

// The tray menu names the app (28f8aa3), and the Go side of the window keeps to its page (A19, A33, A34).
func TestRunWindowAndTray(t *testing.T) {
	t.Parallel()
	_, out := start(t, "tray").wait(t)
	want(t, out, []string{`tray ["stillboard" "" "Show window"`, "enabled false"})
	_, out = start(t, "navigate").wait(t)
	want(t, out, []string{"own page agrees: true", "other site agrees: false", "new window opens: false"})
	_, out = start(t, "loopdead").wait(t)
	want(t, out, []string{"status link failed"})
}

// Run makes the folders private and the runtime folder (A45, A46).
func TestRunFolders(t *testing.T) {
	t.Parallel()
	_, out := start(t, "folders", "XDG_RUNTIME_DIR=").wait(t)
	want(t, out, []string{"mode stillboard -rwx------", "mode crash.log -rw-------"})
	dir := fmt.Sprintf("/run/user/%d", os.Getuid())
	if fi, err := os.Stat(dir); err == nil && fi.IsDir() && fi.Mode().Perm() == 0o700 {
		want(t, out, []string{fmt.Sprintf("runtime dir %q", dir)})
	}
}

// A SIGHUP that nohup ignores does not quit the app (A49).
func TestRunNohup(t *testing.T) {
	t.Parallel()
	bin := childBinary(t)
	dir := t.TempDir()
	env := append(os.Environ(), "XDG_RUNTIME_DIR="+dir, "XDG_CACHE_HOME="+dir, "XDG_CONFIG_HOME="+dir,
		"HOME="+dir, "TUIOS_SOCKET="+filepath.Join(dir, "none.sock"), "APPIMAGE=", "APPDIR=",
		"WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1")
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := startIn(t, bin, "idle", env, []string{"sh", "-c", `trap "" HUP; exec "$0" -test.run='^$'`, bin})
	ms(1500)
	_ = p.cmd.Process.Signal(syscall.SIGHUP)
	ms(1000)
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

// fakeMyGo makes a go.mod in dir that replaces MyGo with a copy that has the fake backend of testdata/mygo_fake.go.txt.
// The copy is a folder of links to the files of the module, so it costs no disk. It gives the path of the go.mod.
func fakeMyGo(dir string) (string, error) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/egoist/mygo").Output()
	if err != nil {
		return "", err
	}
	src := strings.TrimSpace(string(out))
	copyDir := filepath.Join(dir, "mygo")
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
	mod, err := os.ReadFile(filepath.Join("..", "go.mod"))
	if err != nil {
		return "", err
	}
	sum, err := os.ReadFile(filepath.Join("..", "go.sum"))
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "child.sum"), sum, 0o600); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "child.mod")
	return path, os.WriteFile(path, append(mod, fmt.Sprintf("\nreplace github.com/egoist/mygo => %s\n", copyDir)...), 0o600)
}

// MyGo ends the process itself when the event loop goes on after a quit. The watchdog must already have its ok, or it
// sends a second stop frame (A40).
func TestRunStuckEventLoop(t *testing.T) {
	t.Parallel()
	_, out := start(t, "stuckloop").wait(t)
	want(t, out, []string{`WATCHDOG pipe ended with "ok"`})
}

// A save of the theme does not hold the service mutex while the main thread changes the theme: a tray click at that
// time must not wait for the save for ever (A23).
func TestRunThemeSaveNoDeadlock(t *testing.T) {
	t.Parallel()
	_, out := start(t, "deadlock").wait(t)
	want(t, out, []string{"NO DEADLOCK"})
}

// A hand edit of app.theme gives the window the new theme at the next status (A9).
func TestRunThemeHandEdit(t *testing.T) {
	t.Parallel()
	_, out := start(t, "themeedit").wait(t)
	want(t, out, []string{"theme after the hand edit: dark"})
}

// A closed reader of stderr (a tee that ended, a parent that died) must not kill the app at its next log line (A36).
func TestRunBrokenStderr(t *testing.T) {
	t.Parallel()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(childBinary(t), "-test.run=^$")
	cmd.Env = append(freshEnv(t), "SB_CASE=idle")
	cmd.Stderr = w
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	r.Close() // the reader ends before the first log line of the app
	ms(1500)
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); err != nil {
		t.Errorf("the app ended with %v", err)
	}
}

// A start just after a crash waits for the watchdog, which holds the instance lock while it sends, and then runs
// (A31, L49).
func TestRunStartAfterCrash(t *testing.T) {
	t.Parallel()
	p := start(t, "idle", "SB_WATCHDOG_HOLDS=1s")
	ms(2500)
	_ = p.cmd.Process.Kill()
	ms(300)
	second := p.again(t, "second", "")
	code, out := second.wait(t)
	want(t, out, []string{"the crash watchdog has the instance lock", "second start runs"}, "already running")
	if code != 0 {
		t.Errorf("exit %d", code)
	}
	_, _ = p.wait(t)
}

// The page process dies (out of memory): the window loads its page again (A16).
func TestRunPageCrash(t *testing.T) {
	t.Parallel()
	_, out := start(t, "pagecrash").wait(t)
	want(t, out, []string{"page loads after the crash: true"})
}
