package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// streamServer reads one request, writes the lines and closes. With hold it keeps the connection open.
func streamServer(t *testing.T, lines []string, hold bool) (string, chan map[string]any) {
	t.Helper()
	dir, err := os.MkdirTemp("", "sb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	got := make(chan map[string]any, 4)
	serveStream(t, path, lines, hold, got)
	return path, got
}

func serveStream(t *testing.T, path string, lines []string, hold bool, got chan map[string]any) {
	t.Helper()
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				line, _ := bufio.NewReader(c).ReadBytes('\n')
				var req map[string]any
				json.Unmarshal(line, &req)
				got <- req
				for _, l := range lines {
					c.Write([]byte(l + "\n"))
				}
				if hold {
					buf := make([]byte, 1)
					c.Read(buf)
				}
			}()
		}
	}()
}

const ack = `{"id":1,"result":{"type":"subscribed","seq":118,"boot_id":"b1"}}`

func evt(seq, typ string) string {
	return `{"seq":` + seq + `,"type":"` + typ + `","session":"s","window":"w","boot_id":"b1"}`
}

func TestWatchSubscribe(t *testing.T) {
	path, got := streamServer(t, []string{ack, evt("119", "agent-state"), evt("120", "window-focused"), evt("121", "window-closed"), evt("122", "agent-seen"), evt("123", "window-retitled")}, false)
	n := 0
	cur, err := Watch(t.Context(), path, Cursor{}, func() { n++ })
	req := <-got
	params, _ := req["params"].(map[string]any)
	want := []any{"agent-state", "window-closed", "agent-seen", "window-focused", "window-retitled", "agent-activity"}
	if req["verb"] != "subscribe" || !reflect.DeepEqual(params["types"], want) {
		t.Fatalf("bad request: %v", req)
	}
	if _, ok := params["after_seq"]; ok {
		t.Fatalf("after_seq set: %v", req)
	}
	if n != 6 || cur != (Cursor{123, "b1"}) || err == nil {
		t.Fatalf("n=%d cur=%+v err=%v", n, cur, err)
	}
}

// Only the subagent start and stop entries of agent-activity call fn, each kind on its own. Every entry moves the
// cursor.
func TestWatchActivity(t *testing.T) {
	act := func(seq int, kind string) string {
		return `{"seq":` + strconv.Itoa(seq) + `,"type":"agent-activity","session":"s","window":"w","boot_id":"b1","entry":{"kind":"` + kind + `","tool":"Bash"}}`
	}
	for _, tc := range []struct {
		kinds []string
		want  int // fn calls, with the live call
	}{
		{[]string{"subagent_start", "subagent_stop", "tool"}, 3},
		{[]string{"subagent_start", "tool", "tool"}, 2},
		{[]string{"subagent_stop", "prompt", "tool"}, 2},
		{[]string{"tool", "prompt"}, 1},
	} {
		lines := []string{ack}
		for i, k := range tc.kinds {
			lines = append(lines, act(119+i, k))
		}
		path, _ := streamServer(t, lines, false)
		n := 0
		cur, _ := Watch(t.Context(), path, Cursor{}, func() { n++ })
		if want := (Cursor{uint64(118 + len(tc.kinds)), "b1"}); n != tc.want || cur != want {
			t.Errorf("%v: %d calls, cursor %+v, want %d, %+v", tc.kinds, n, cur, tc.want, want)
		}
	}
}

func TestWatchResume(t *testing.T) {
	path, got := streamServer(t, []string{ack}, false)
	Watch(t.Context(), path, Cursor{120, "b1"}, func() {})
	params, _ := (<-got)["params"].(map[string]any)
	if params["after_seq"] != float64(120) || params["boot_id"] != "b1" {
		t.Fatalf("bad params: %v", params)
	}
}

func TestWatchGap(t *testing.T) {
	path, _ := streamServer(t, []string{`{"id":1,"result":{"type":"subscribed","seq":7,"boot_id":"b2"}}`, `{"type":"gap","reason":"boot_changed","boot_id":"b2"}`}, false)
	n := 0
	cur, _ := Watch(t.Context(), path, Cursor{3, "b1"}, func() { n++ })
	if n != 2 || cur != (Cursor{7, "b2"}) {
		t.Fatalf("n=%d cur=%+v", n, cur)
	}
}

func TestWatchRefused(t *testing.T) {
	path, _ := streamServer(t, []string{`{"id":1,"error":{"code":"invalid_params","message":"x"}}`}, false)
	n := 0
	cur, err := Watch(t.Context(), path, Cursor{5, "b1"}, func() { n++ })
	if n != 0 || cur != (Cursor{}) || err == nil || !strings.Contains(err.Error(), "invalid_params") {
		t.Fatalf("n=%d cur=%+v err=%v", n, cur, err)
	}
}

// A reply that does not come, or that is not JSON, keeps the cursor for the next try.
func TestWatchBadReply(t *testing.T) {
	from := Cursor{5, "b1"}
	for _, lines := range [][]string{nil, {"not json"}} {
		path, _ := streamServer(t, lines, false)
		n := 0
		cur, err := Watch(t.Context(), path, from, func() { n++ })
		if n != 0 || cur != from || err == nil || !strings.Contains(err.Error(), "tuios reply") {
			t.Errorf("reply %q: n=%d cur=%+v err=%v", lines, n, cur, err)
		}
	}
}

func TestWatchCancel(t *testing.T) {
	path, _ := streamServer(t, []string{ack}, true)
	ctx, cancel := context.WithCancel(t.Context())
	live := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		_, err := Watch(ctx, path, Cursor{}, func() { live <- struct{}{} })
		done <- err
	}()
	<-live
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Watch did not return")
	}
}

func TestTriggers(t *testing.T) {
	old := retry
	retry = 10 * time.Millisecond
	t.Cleanup(func() { retry = old })
	dir, err := os.MkdirTemp("", "sb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	lines := make(chan string, 100)
	ch := Triggers(ctx, path, func(format string, a ...any) { lines <- fmt.Sprintf(format, a...) })
	wait := func(what string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal("no trigger: " + what)
		}
	}
	wait("failed try")
	wait("second failed try") // the same error: no new line
	if n := len(lines); n != 1 {
		t.Fatalf("%d log lines for the same error, want 1", n)
	}
	if l := <-lines; !strings.HasPrefix(l, "tuios subscribe: tuios is not running at ") {
		t.Fatalf("log line %q", l)
	}
	serveStream(t, path, []string{ack, evt("119", "agent-state")}, true, make(chan map[string]any, 8))
	wait("ack")
	wait("event")
}

// A tuios error can quote a secret: the log line masks it.
func TestTriggersMasksError(t *testing.T) {
	path, _ := streamServer(t, []string{`{"id":1,"error":{"code":"denied","message":"token=Zq7hunter"}}`}, false)
	lines := make(chan string, 8)
	Triggers(t.Context(), path, func(format string, a ...any) { lines <- fmt.Sprintf(format, a...) })
	if l := <-lines; strings.Contains(l, "Zq7hunter") || !strings.Contains(l, "denied") {
		t.Fatalf("log line %q", l)
	}
}

func TestWatchCancelDuringDial(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	from := Cursor{5, "b1"}
	cur, err := Watch(ctx, filepath.Join(t.TempDir(), "none.sock"), from, func() {})
	if err != nil || cur != from {
		t.Fatalf("cur=%+v err=%v", cur, err)
	}
}

// tuios accepts the connection and never answers. List and Watch each give up after [callWait] with no time limit of the
// caller, so the loop cannot stop for ever.
func TestSilentDaemonTimesOut(t *testing.T) {
	old := callWait
	callWait = 100 * time.Millisecond
	defer func() { callWait = old }()
	path, _ := streamServer(t, nil, true)
	for name, f := range map[string]func() error{
		"List":  func() error { _, err := List(context.Background(), path); return err },
		"Watch": func() error { _, err := Watch(context.Background(), path, Cursor{}, func() {}); return err },
	} {
		t0 := time.Now()
		if err := f(); err == nil || time.Since(t0) > time.Second {
			t.Errorf("%s: error %v after %v", name, err, time.Since(t0))
		}
	}
}
