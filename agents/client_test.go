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
	_, err := List(t.Context(), filepath.Join(t.TempDir(), "none.sock"))
	if err == nil || !strings.Contains(err.Error(), "tuios is not running") {
		t.Fatalf("err = %v", err)
	}
}

func TestSocketPath(t *testing.T) {
	t.Setenv("TUIOS_SOCKET", "/x/s.sock")
	if got := SocketPath(); got != "/x/s.sock" {
		t.Fatalf("got %q", got)
	}
	t.Setenv("TUIOS_SOCKET", "")
	t.Setenv("XDG_RUNTIME_DIR", "/r")
	if got := SocketPath(); got != "/r/tuios/tuios.sock" {
		t.Fatalf("got %q", got)
	}
}
