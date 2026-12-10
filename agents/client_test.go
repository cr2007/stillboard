package agents

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeServer answers one request with reply and sends the request to the channel.
func fakeServer(t *testing.T, reply string) (string, chan map[string]any) {
	t.Helper()
	dir, err := os.MkdirTemp("", "sb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := make(chan map[string]any, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		line, _ := bufio.NewReader(c).ReadBytes('\n')
		var req map[string]any
		json.Unmarshal(line, &req)
		got <- req
		c.Write([]byte(reply + "\n"))
	}()
	return path, got
}

func TestListReply(t *testing.T) {
	path, got := fakeServer(t, `{"id":1,"result":{"type":"agent_list","agents":[{"name":"a","state":"working"},{"name":"b","root":{"session":"s","window":"w1"}}],"total":2}}`)
	list, err := List(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	req := <-got
	params, _ := req["params"].(map[string]any)
	if req["verb"] != "list-agents" || params["all_sessions"] != true {
		t.Fatalf("bad request: %v", req)
	}
	if len(list) != 2 || list[0].Name != "a" || list[1].Name != "b" {
		t.Fatalf("bad list: %+v", list)
	}
	if list[1].Root == nil || list[1].Root.Window != "w1" {
		t.Fatalf("bad root: %+v", list[1].Root)
	}
}

func TestListError(t *testing.T) {
	path, _ := fakeServer(t, `{"id":1,"error":{"code":"bad_param","message":"no such param"}}`)
	_, err := List(t.Context(), path)
	if err == nil || !strings.Contains(err.Error(), "bad_param") {
		t.Fatalf("err = %v", err)
	}
}

func TestListNoDaemon(t *testing.T) {
	_, err := List(t.Context(), filepath.Join(t.TempDir(), "none", "none.sock"))
	if err == nil || !strings.Contains(err.Error(), "tuios is not running") {
		t.Fatalf("err = %v", err)
	}
}

func TestSocketPath(t *testing.T) {
	t.Setenv("TUIOS_SOCKET", "/x/s.sock")
	if got := SocketPath(); got != "/x/s.sock" {
		t.Fatalf("got %q", got)
	}
	env := map[string]string{"XDG_RUNTIME_DIR": "/r"}
	getenv := func(k string) string { return env[k] }
	if got := socketPath("linux", getenv); got != filepath.Join("/r", "tuios", "tuios.sock") {
		t.Fatalf("got %q", got)
	}
	env["TUIOS_SERVER"] = "work"
	if got := socketPath("linux", getenv); got != filepath.Join("/r", "tuios", "servers", "work", "tuios.sock") {
		t.Fatalf("named server: got %q", got)
	}
	env["TUIOS_SERVER"] = "../x"
	if got := socketPath("linux", getenv); got != "" {
		t.Fatalf("bad server name: got %q", got)
	}
}

func TestSocketPathWindows(t *testing.T) {
	env := map[string]string{"LOCALAPPDATA": `C:\L`, "USERPROFILE": `C:\U`}
	getenv := func(k string) string { return env[k] }
	if got := socketPath("windows", getenv); got != filepath.Join(`C:\L`, "tuios", "tuios.sock") {
		t.Errorf("LOCALAPPDATA: got %q", got)
	}
	env["LOCALAPPDATA"] = ""
	if got := socketPath("windows", getenv); got != filepath.Join(`C:\U`, "AppData", "Local", "tuios", "tuios.sock") {
		t.Errorf("USERPROFILE: got %q", got)
	}
	env["USERPROFILE"] = ""
	if got := socketPath("windows", getenv); got != "" {
		t.Errorf("no folder: got %q", got)
	}
	if _, err := List(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "no tuios socket path") {
		t.Errorf("empty path: %v", err)
	}
}

func TestFocus(t *testing.T) {
	path, got := fakeServer(t, `{"id":1,"result":{"type":"window_focused","focused_window_id":"w2"}}`)
	if err := Focus(t.Context(), path, Agent{Window: "w2", Session: "work"}); err != nil {
		t.Fatal(err)
	}
	req := <-got
	params, _ := req["params"].(map[string]any)
	if req["verb"] != "focus-window" || params["session"] != "work" || params["window"] != "w2" || len(params) != 2 {
		t.Fatalf("bad request: %v", req)
	}
}

func TestFocusNoSession(t *testing.T) {
	path, got := fakeServer(t, `{"id":1,"error":{"code":"window_not_found","message":"no window w9"}}`)
	err := Focus(t.Context(), path, Agent{Window: "w9"})
	if err == nil || !strings.Contains(err.Error(), "window_not_found") {
		t.Fatalf("err = %v", err)
	}
	if params, _ := (<-got)["params"].(map[string]any); len(params) != 1 || params["window"] != "w9" {
		t.Fatalf("params %v, want the window only", params)
	}
}

func TestListSession(t *testing.T) {
	path, _ := fakeServer(t, `{"id":1,"result":{"agents":[{"session":"work","window_id":"w1"}]}}`)
	list, err := List(t.Context(), path)
	if err != nil || len(list) != 1 || list[0].Session != "work" {
		t.Fatalf("list %+v, err %v", list, err)
	}
}

func TestListRefusesLongLine(t *testing.T) {
	path, _ := fakeServer(t, `{"id":1,"result":{"agents":[{"name":"`+strings.Repeat("a", maxLine)+`"}]}}`)
	if _, err := List(t.Context(), path); err == nil || !strings.Contains(err.Error(), "over 4 MiB") {
		t.Fatalf("err %v", err)
	}
}
