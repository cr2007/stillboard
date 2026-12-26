// Command stillboard paints the tuios agent board.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"image/png"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/app"
	"github.com/cr2007/stillboard/board"
	"github.com/cr2007/stillboard/watchdog"

	// the data views register themselves for app and run
	_ "github.com/cr2007/stillboard/views/contrib"
	_ "github.com/cr2007/stillboard/views/repos"
	_ "github.com/cr2007/stillboard/views/stocks"
)

// usage is the command line help, printed for an unknown command.
const usage = "usage: stillboard render -o FILE.png [-w W -h H] [-agents FILE.json -at TIME] | stillboard run | stillboard [app]"

// main starts the app with no command, else runs the command in os.Args[1].
func main() {
	if len(os.Args) < 2 { // the packaged apps start it so
		os.Exit(app.Run(os.Stderr))
	}
	switch os.Args[1] {
	case "render":
		os.Exit(render(os.Args[2:], os.Stderr))
	case "run":
		os.Exit(run(os.Args[2:], os.Stderr))
	case "watchdog": // hidden: the app and run start it
		signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE) // a closed stderr must not end the stop frame
		os.Exit(watchdog.Main(os.Args[2:]))
	case "app":
		if len(os.Args) > 2 {
			fmt.Fprintln(os.Stderr, "app: unexpected argument", os.Args[2])
			os.Exit(2)
		}
		os.Exit(app.Run(os.Stderr))
	}
	fmt.Fprintln(os.Stderr, usage)
	os.Exit(2)
}

// render paints the live board to a PNG file and returns the exit code.
func render(args []string, stderr io.Writer) int {
	// Step 1: read and check the flags.
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("o", "", "output PNG file")
	w := fs.Int("w", 800, "width in pixels")
	h := fs.Int("h", 480, "height in pixels")
	// A fixed list and time give the same PNG on each machine: the release checks use it.
	file := fs.String("agents", "", "read the agents from this JSON file, not from tuios")
	at := fs.String("at", "", "paint at this RFC 3339 time, not now")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "render: unexpected argument", fs.Arg(0))
		return 2
	}
	if *out == "" {
		fmt.Fprintln(stderr, "-o FILE.png is needed")
		return 2
	}
	outside := func(v int) bool { return v < 100 || v > 4000 }
	if outside(*w) || outside(*h) {
		fmt.Fprintln(stderr, "-w and -h must be 100 to 4000")
		return 2
	}
	now := time.Now()
	if *at != "" {
		t, err := time.Parse(time.RFC3339, *at)
		if err != nil {
			fmt.Fprintln(stderr, "-at:", err)
			return 2
		}
		now = t
	}
	// Step 2: get the agents and paint the board.
	list, err := agentList(*file)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	c := screen.NewSize(*w, *h, false)
	board.Frame(c, agents.Build(list, now), now, true, false) // no panel: no button to name
	// Step 3: write the PNG. A failed write removes the file.
	f, err := os.Create(*out)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	err = png.Encode(f, c.Paletted)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(*out)
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// agentList reads the agents from file, or from tuios when file is empty.
func agentList(file string) ([]agents.Agent, error) {
	if file == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return agents.List(ctx, agents.SocketPath())
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var r struct{ Agents []agents.Agent }
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return r.Agents, nil
}
