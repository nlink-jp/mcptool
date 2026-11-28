// Command mcpsnap records what an MCP server shows its clients — its
// instructions, its tools/list, and the answers of named tools to calls they
// must refuse — and compares two records (design §7). It is used with go run
// to check a migration onto mcptool; it is not distributed.
//
//	mcpsnap record [-call t1,t2] [-probes unknown,type,empty] -- <command> [args] > snap.json
//	mcpsnap diff before.json after.json   # exit 1 on a difference
//
// It sends only calls a tool must refuse, and only to the tools named with
// -call: by default an unknown argument and a wrong type; no arguments for a
// tool with required ones only with -probes …,empty (older code checks
// required arguments inside handlers). A handler that reads no arguments
// really runs in older code.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/nlink-jp/mcp/client"

	"github.com/nlink-jp/mcptool/internal/jsonw"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: mcpsnap record [-call t1,t2] [-probes unknown,type,empty] -- <command> [args] | mcpsnap diff before.json after.json")
		return 2
	}
	switch args[0] {
	case "record":
		return recordCmd(args[1:], stdout, stderr)
	case "diff":
		return diffCmd(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "mcpsnap: unknown command %q\n", args[0])
	return 2
}

func recordCmd(args []string, stdout, stderr io.Writer) int {
	// The child writes its stderr through a copying goroutine while this
	// function writes its own messages: one lock for both.
	stderr = &lockedWriter{w: stderr}
	fs := flag.NewFlagSet("record", flag.ContinueOnError)
	fs.SetOutput(stderr)
	calls := fs.String("call", "", "comma-separated tools to send calls they must refuse")
	probeList := fs.String("probes", "", "comma-separated kinds of call: unknown, type, empty (default unknown,type)")
	timeout := fs.Duration("timeout", 60*time.Second, "the whole recording's deadline")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sel, err := parseProbes(*probeList)
	if err != nil {
		fmt.Fprintln(stderr, "mcpsnap:", err)
		return 2
	}
	cmdline := fs.Args()
	if len(cmdline) == 0 {
		fmt.Fprintln(stderr, "mcpsnap record: no command after --")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	cmd := exec.Command(cmdline[0], cmdline[1:]...)
	cmd.Stderr = stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		fmt.Fprintln(stderr, "mcpsnap:", err)
		return 1
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		fmt.Fprintln(stderr, "mcpsnap:", err)
		return 1
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(stderr, "mcpsnap:", err)
		return 1
	}
	kill := func() { _ = cmd.Process.Kill() }
	defer func() { _ = in.Close(); _ = cmd.Wait() }()
	conn, err := client.NewLineConn(out, in, kill, client.LineOptions{})
	if err != nil {
		kill()
		fmt.Fprintln(stderr, "mcpsnap:", err)
		return 1
	}
	c, err := client.Open(ctx, conn, client.Options{})
	if err != nil {
		kill()
		fmt.Fprintln(stderr, "mcpsnap: open:", err)
		return 1
	}
	defer c.Close()
	snap, err := record(ctx, c, splitCalls(*calls), sel)
	if err != nil {
		kill()
		fmt.Fprintln(stderr, "mcpsnap:", err)
		return 1
	}
	b, err := jsonw.Marshal(snap)
	if err != nil {
		fmt.Fprintln(stderr, "mcpsnap:", err)
		return 1
	}
	_, _ = stdout.Write(append(b, '\n'))
	return 0
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func diffCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 {
		fmt.Fprintln(stderr, "usage: mcpsnap diff before.json after.json")
		return 2
	}
	before, err := load(args[0])
	if err == nil {
		var after *Snapshot
		if after, err = load(args[1]); err == nil {
			lines := diff(before, after)
			for _, l := range lines {
				fmt.Fprintln(stdout, l)
			}
			if len(lines) > 0 {
				return 1
			}
			return 0
		}
	}
	fmt.Fprintln(stderr, "mcpsnap:", err)
	return 2
}

func load(path string) (*Snapshot, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, errors.New(path + ": not a mcpsnap record")
	}
	return &s, nil
}
