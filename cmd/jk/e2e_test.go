package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/config"
)

func TestBinaryStdioMCPE2E(t *testing.T) {
	// Strictly local httptest server — never touches real Jenkins.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/json":
			w.Header().Set("X-Jenkins", "2.580.3")
			_, _ = io.WriteString(w, `{"mode":"NORMAL","numExecutors":4,"quietingDown":false,"useSecurity":true,"description":"e2e-mock"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	binPath := filepath.Join(t.TempDir(), "jk")
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build jk binary: %v\n%s", err, out)
	}

	home := t.TempDir()
	cfgDir := filepath.Join(home, ".config", "jk")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgBytes, _ := json.Marshal(config.New(srv.URL, "admin", "tok"))
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), cfgBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-07-28"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"events/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"jenkins_server","arguments":{}}}`,
	}, "\n") + "\n"

	cmd := exec.Command(binPath, "mcp")
	cmd.Stdin = strings.NewReader(input)
	cmd.Env = []string{
		"HOME=" + home,
		"PATH=" + os.Getenv("PATH"),
		"NO_COLOR=1",
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("jk mcp exited with error: %v\nstderr:\n%s\nstdout:\n%s", err, stderr.String(), stdout.String())
	}

	// Every single line on stdout MUST be valid JSON-RPC 2.0 (strict stdout isolation).
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 JSON-RPC lines on stdout, got %d:\n%s", len(lines), stdout.String())
	}
	byID := map[int]map[string]any{}
	for _, line := range lines {
		var msg map[string]any
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("non-JSON-RPC line leaked onto stdout: %q (%v)", line, err)
		}
		if msg["jsonrpc"] != "2.0" {
			t.Fatalf("missing jsonrpc 2.0: %v", msg)
		}
		if id, ok := msg["id"].(float64); ok {
			byID[int(id)] = msg
		}
	}

	tools := byID[2]["result"].(map[string]any)["tools"].([]any)
	if len(tools) < 45 {
		t.Fatalf("expected >= 45 MCP tools, got %d", len(tools))
	}
	evTypes := byID[3]["result"].(map[string]any)["eventTypes"].([]any)
	if len(evTypes) != 6 {
		t.Fatalf("expected 6 MCP event types, got %d", len(evTypes))
	}
	srvRes := byID[4]["result"].(map[string]any)
	if srvRes["isError"] != false {
		t.Fatalf("jenkins_server failed: %v", srvRes)
	}
}

func TestMainVersionExitCode(t *testing.T) {
	origArgs, origExit := os.Args, exitFunc
	t.Cleanup(func() {
		os.Args, exitFunc = origArgs, origExit
	})
	os.Args = []string{"jk", "--version"}
	got := -1
	exitFunc = func(code int) { got = code }
	main()
	if got != 0 {
		t.Fatalf("main(--version) exited with %d, want 0", got)
	}
}
