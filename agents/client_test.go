package agents

import (
	"path/filepath"
	"strings"
	"testing"
)

// fakeServer answers each request with reply and sends the request to the channel.
func fakeServer(t *testing.T, reply string) (string, chan map[string]any) {
	return streamServer(t, []string{reply}, false)
}

func TestListReply(t *testing.T) {
	path, got := fakeServer(t, `{"id":1,"result":{"type":"agent_list","agents":[{"name":"a","state":"working"},{"name":"b","session":"work","root":{"session":"s","window":"w1"}}],"total":2}}`)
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
	if list[1].Root == nil || list[1].Root.Window != "w1" || list[1].Session != "work" {
		t.Fatalf("bad root or session: %+v", list[1])
	}
}

// TestListRefuses checks that a bad reply is an error: a tuios error, a line over 4 MiB, and a reply with no
// "agents" field (a wrong or newer peer), which is not an empty list.
func TestListRefuses(t *testing.T) {
	for _, tc := range []struct{ reply, want string }{
		{`{"id":1,"error":{"code":"bad_param","message":"no such param"}}`, "bad_param"},
		{`{"id":1,"result":{"agents":[{"name":"` + strings.Repeat("a", maxLine) + `"}]}}`, "over 4 MiB"},
		{`{"id":1,"result":{}}`, "no agents field"},
		{`{"id":1,"result":{"rows":[]}}`, "no agents field"},
		{`{"id":1,"result":null}`, "no agents field"},
	} {
		path, _ := fakeServer(t, tc.reply)
		if l, err := List(t.Context(), path); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%.60s: err %v, %d agents", tc.reply, err, len(l))
		}
	}
}

// TestNoDaemon checks that List and Watch name a missing tuios.
func TestNoDaemon(t *testing.T) {
	path := filepath.Join(t.TempDir(), "none", "none.sock")
	_, errList := List(t.Context(), path)
	_, errWatch := Watch(t.Context(), path, Cursor{}, func() {})
	for _, err := range []error{errList, errWatch} {
		if err == nil || !strings.Contains(err.Error(), "tuios is not running") {
			t.Errorf("err = %v", err)
		}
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
