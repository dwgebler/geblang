package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMcpStdioClient_TalksToAChildServerOnEveryRuntimePair(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	project := t.TempDir()
	server := filepath.Join(project, "server.gb")
	client := filepath.Join(project, "client.gb")
	if err := os.WriteFile(server, []byte(`import io;
import mcp;

/** Add two numbers. */
func add(int a, int b): int {
    io.println("noise on stdout");
    return a + b;
}

/** Report progress and log. */
func work(mcp.Context ctx): string {
    ctx.progress(1, 2, "half");
    ctx.log("info", "working");
    return "done";
}

mcp.server({"name": "child", "version": "2.0.0"}).tool(add).tool(work).serveStdio();
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(client, []byte(`import io;
import mcp;
import sys;

let args = sys.args();
list<string> serverArgs = ["run"];
if (args[2] == "eval") {
    serverArgs.push("--disable-vm");
}
serverArgs.push(args[1]);
let c = mcp.connect({"command": args[0], "args": serverArgs, "protocolVersion": args[3]});
io.println("${c.version} ${c.serverInfo["name"]} ${c.serverInfo["version"]}");
io.println(c.tools().map((dict<string, any> t) => t["name"]).join(","));
io.println(c.callTool("add", {"a": 2, "b": 3})["content"][0]["text"]);
let r = c.callTool("work", {}, {
    "onProgress": func(dict<string, any> p): void { io.println("progress ${p["progress"]}/${p["total"]} ${p["message"]}"); },
    "onLog": func(dict<string, any> m): void { io.println("log ${m["level"]} ${m["data"]}"); },
    "logLevel": "info",
});
io.println(r["content"][0]["text"]);
c.close();
`), 0o644); err != nil {
		t.Fatal(err)
	}
	away := t.TempDir()
	env := append(os.Environ(), "XDG_CACHE_HOME="+filepath.Join(t.TempDir(), "cache"))
	body := "child 2.0.0\nadd,work\n5\nprogress 1/2 half\nlog info working\ndone\n"

	for _, version := range []string{"2026-07-28", "2025-11-25"} {
		for _, clientMode := range []string{"vm", "eval"} {
			for _, serverMode := range []string{"vm", "eval"} {
				args := []string{"run"}
				if clientMode == "eval" {
					args = append(args, "--disable-vm")
				}
				args = append(args, client, bin, server, serverMode, version)
				cmd := exec.Command(bin, args...)
				cmd.Dir = away
				cmd.Env = env
				var stdout, stderr bytes.Buffer
				cmd.Stdout, cmd.Stderr = &stdout, &stderr

				// Act
				err := cmd.Run()

				// Assert
				want := version + " " + body
				if err != nil || stdout.String() != want {
					t.Fatalf("%s client %s, server %s: %v\noutput %q\nwant   %q\nstderr %q", version, clientMode, serverMode, err, stdout.String(), want, stderr.String())
				}
				if stderr.String() != "noise on stdout\n" {
					t.Fatalf("%s client %s, server %s: server stderr not forwarded, got %q", version, clientMode, serverMode, stderr.String())
				}
			}
		}
	}
}
