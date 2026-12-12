// Command mcp-smoke starts the claudesaurus MCP server the way a chat does and prints its
// answer to tools/list, the raw line, so that the Go server's tool definitions can be compared
// byte for byte with the TypeScript server's:
//
//	mcp-smoke -subagent 0                         # the Go server
//	mcp-smoke -subagent 0 -- node dist/mcp.cjs    # any other server, here the TypeScript one
//
// -subagent sets CLAUDESAURUS_SUBAGENT, which adds the ask_parent tool. With -check the answer
// to initialize and to a tools/call without a chat are printed too. "mcp-smoke serve" is the
// server itself, on stdin and stdout.
//
// With -replay the server is started once for every line of a file and given that line alone;
// what it answers is printed, an empty line for no answer. Run against both servers, this
// compares how they treat requests of every kind:
//
//	mcp-smoke -subagent 1 -replay internal/mcp/testdata/requests.jsonl -- node ../dist/mcp.cjs
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/mcp"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		mcp.Main()
		return
	}
	subagent := flag.String("subagent", "0", "the value of CLAUDESAURUS_SUBAGENT: 0, or 1 for a chat started as a subagent")
	socket := flag.String("socket", "", "the value of CLAUDESAURUS_CHAT_SOCKET: the socket of a chat to call, none by default")
	check := flag.Bool("check", false, "also print the answers to initialize and to a tool call")
	replay := flag.String("replay", "", "a file of requests, one per line, to give the server one at a time")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: mcp-smoke [-subagent 0|1] [-socket path] [-check | -replay file] [-- server command...]\n       mcp-smoke serve\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	command := flag.Args()
	if len(command) == 0 {
		self, err := os.Executable()
		if err != nil {
			fail(err)
		}
		command = []string{self, "serve"}
	}
	start := func() *exec.Cmd {
		server := exec.Command(command[0], command[1:]...)
		server.Env = append(os.Environ(), mcp.SocketEnv+"="+*socket, mcp.SubagentEnv+"="+*subagent)
		server.Stderr = os.Stderr
		return server
	}
	if *replay != "" {
		requests, err := os.ReadFile(*replay)
		if err != nil {
			fail(err)
		}
		for _, request := range strings.Split(strings.TrimSuffix(string(requests), "\n"), "\n") {
			server := start()
			server.Stdin = strings.NewReader(request + "\n")
			answer, err := server.Output()
			if err != nil {
				fail(err)
			}
			if len(answer) == 0 {
				answer = []byte("\n")
			}
			os.Stdout.Write(answer)
		}
		return
	}
	server := start()
	stdin, err := server.StdinPipe()
	if err != nil {
		fail(err)
	}
	stdout, err := server.StdoutPipe()
	if err != nil {
		fail(err)
	}
	if err := server.Start(); err != nil {
		fail(err)
	}
	answers := bufio.NewReader(stdout)
	ask := func(request string, show bool) {
		if _, err := io.WriteString(stdin, request+"\n"); err != nil {
			fail(err)
		}
		answer, err := answers.ReadString('\n')
		if err != nil {
			fail(fmt.Errorf("the server gave no answer to %s: %w", request, err))
		}
		if show {
			fmt.Print(answer)
		}
	}
	ask(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"mcp-smoke","version":"1.0.0"}}}`, *check)
	ask(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, true)
	if *check {
		ask(`{"jsonrpc":"2.0","id":"three","method":"tools/call","params":{"name":"list_subagents","arguments":{}}}`, true)
	}
	stdin.Close()
	if err := server.Wait(); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "mcp-smoke:", err)
	os.Exit(1)
}
