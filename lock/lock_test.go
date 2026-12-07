package lock

import (
	"errors"
	"path/filepath"
	"runtime"
	"testing"
)

func TestTryBusy(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.lock")
	rel, err := Try(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Try(p); !errors.Is(err, ErrBusy) {
		t.Fatalf("want ErrBusy, got %v", err)
	}
	rel()
	rel2, err := Try(p)
	if err != nil {
		t.Fatal(err)
	}
	rel2()
}

func TestTryMakesFolder(t *testing.T) {
	rel, err := Try(filepath.Join(t.TempDir(), "a", "b.lock"))
	if err != nil {
		t.Fatal(err)
	}
	rel()
}

func TestDevicePath(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux only")
	}
	t.Setenv("XDG_RUNTIME_DIR", "/r")
	if got := DevicePath(); got != "/r/opendisplay-device.lock" {
		t.Fatalf("got %q", got)
	}
}

func TestInstancePath(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux only")
	}
	t.Setenv("XDG_CACHE_HOME", "/c")
	got, err := InstancePath()
	if err != nil || got != "/c/stillboard/instance.lock" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestReleaseTwice(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.lock")
	rel, err := Try(p)
	if err != nil {
		t.Fatal(err)
	}
	rel()
	rel2, err := Try(p)
	if err != nil {
		t.Fatal(err)
	}
	rel() // second call must not touch the new lock
	if _, err := Try(p); !errors.Is(err, ErrBusy) {
		t.Fatalf("want ErrBusy, got %v", err)
	}
	rel2()
}
