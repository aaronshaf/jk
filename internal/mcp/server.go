// Package mcp implements a zero-dependency Model Context Protocol (MCP)
// JSON-RPC 2.0 stdio server for jk, including SEP-3415 MCP Events.
package mcp

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	jsonrpcVersion         = "2.0"
	defaultProtocolVersion = "2025-06-18"
	maxScannerBuffer       = 10 * 1024 * 1024
	defaultPollInterval    = 30 * time.Second
	maxPollBackoff         = 5 * time.Minute
	maxSubscriptions       = 16
	maxConcurrentStreams   = 4

	serverInstructions   = "Jenkins CI/CD MCP server backed by jk. Use typed tools (jenkins_build, jenkins_builds, jenkins_failures, jenkins_tests, jenkins_console, jenkins_stages, jenkins_jobs, jenkins_trigger, jenkins_stop, jenkins_queue, jenkins_agents, jenkins_inputs, jenkins_api). Pass profile to target a named ~/.config/jk/config.json profile. Read or subscribe to jenkins:// resources. Use SEP-3415 MCP Events (events/list, events/poll, events/stream) for cursor-resilient build, stage, failure, and approval notifications."
	readOnlyInstructions = " Read-only mode is on: only read tools are listed, and write tools are rejected."

	codeParseError      = -32700
	codeInvalidRequest  = -32600
	codeMethodNotFound  = -32601
	codeInvalidParams   = -32602
	codeResourceFailure = -32002
)

var (
	supportedProtocolVersions = []string{"2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25", "2026-07-28"}
	nullID                    = json.RawMessage("null")
	logLevelRank              = map[string]int{
		"debug": 0, "info": 1, "notice": 2, "warning": 3,
		"error": 4, "critical": 5, "alert": 6, "emergency": 7,
	}
)

// Runner executes a jk CLI invocation with optional stdin and profile,
// returning captured stdout, stderr, and exit code.
type Runner func(ctx context.Context, args []string, stdin, profile string) (stdout, stderr string, exitCode int)

// Option configures a Server.
type Option func(*Server)

// WithReadOnly hides and rejects mutating tools when true.
func WithReadOnly(readOnly bool) Option {
	return func(s *Server) { s.readOnly = readOnly }
}

// WithPollInterval configures subscription and event stream polling cadence.
func WithPollInterval(d time.Duration) Option {
	return func(s *Server) {
		if d > 0 {
			s.pollInterval = d
		}
	}
}

// WithNow overrides the clock for tests.
func WithNow(fn func() time.Time) Option {
	return func(s *Server) {
		if fn != nil {
			s.now = fn
		}
	}
}

// Server serves MCP JSON-RPC 2.0 requests over newline-delimited stdio.
type Server struct {
	version      string
	run          Runner
	tools        []toolDef
	byName       map[string]toolDef
	readOnly     bool
	pollInterval time.Duration
	now          func() time.Time
	events       *eventEngine

	writeMu sync.Mutex
	writer  io.Writer

	mu            sync.Mutex
	inFlight      map[string]context.CancelFunc
	subs          map[string]string
	activeStreams int
	logLevel      string
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// NewServer creates a new jk MCP server.
func NewServer(version string, run Runner, opts ...Option) *Server {
	if version == "" {
		version = "dev"
	}
	if run == nil {
		run = func(context.Context, []string, string, string) (string, string, int) {
			return "", "runner not configured", 70
		}
	}
	tools := registeredTools()
	byName := make(map[string]toolDef, len(tools))
	for _, t := range tools {
		byName[t.Name] = t
	}
	s := &Server{
		version:      version,
		run:          run,
		tools:        tools,
		byName:       byName,
		pollInterval: defaultPollInterval,
		now:          time.Now,
		inFlight:     map[string]context.CancelFunc{},
		subs:         map[string]string{},
		logLevel:     "info",
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	s.events = newEventEngine(s.run, s.pollInterval, s.now)
	return s
}

func (s *Server) visibleTools() []toolDef {
	if !s.readOnly {
		return s.tools
	}
	out := make([]toolDef, 0, len(s.tools))
	for _, t := range s.tools {
		if t.ReadOnly {
			out = append(out, t)
		}
	}
	return out
}

// Serve reads newline-delimited JSON-RPC messages from in and writes responses to out.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	sessCtx, sessCancel := context.WithCancel(ctx)
	defer sessCancel()

	s.writeMu.Lock()
	s.writer = out
	s.writeMu.Unlock()

	subDone := make(chan struct{})
	go func() {
		defer close(subDone)
		s.watchSubscriptions(sessCtx)
	}()

	var wg sync.WaitGroup
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), maxScannerBuffer)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			s.writeResponse(rpcResponse{
				JSONRPC: jsonrpcVersion,
				ID:      nullID,
				Error:   &rpcError{Code: codeParseError, Message: "parse error: " + err.Error()},
			})
			continue
		}
		if req.JSONRPC != jsonrpcVersion || req.Method == "" {
			id := req.ID
			if len(id) == 0 {
				id = nullID
			}
			s.writeResponse(rpcResponse{
				JSONRPC: jsonrpcVersion,
				ID:      id,
				Error:   &rpcError{Code: codeInvalidRequest, Message: "invalid JSON-RPC 2.0 request"},
			})
			continue
		}

		// Handle notifications (no ID)
		if len(req.ID) == 0 || string(req.ID) == "null" {
			s.handleNotification(req)
			continue
		}

		// Dispatch concurrent-safe methods in goroutines, sync methods inline
		switch req.Method {
		case "tools/call", "resources/read", "events/poll", "events/stream":
			reqCtx, reqCancel := context.WithCancel(sessCtx)
			idKey := string(req.ID)
			s.mu.Lock()
			s.inFlight[idKey] = reqCancel
			s.mu.Unlock()
			wg.Add(1)
			go func(r rpcRequest, rCtx context.Context, cancel context.CancelFunc, key string) {
				defer wg.Done()
				defer func() {
					cancel()
					s.mu.Lock()
					delete(s.inFlight, key)
					s.mu.Unlock()
				}()
				s.handleRequestSafe(rCtx, r)
			}(req, reqCtx, reqCancel, idKey)
		default:
			s.handleRequestSafe(sessCtx, req)
		}
	}

	// Wait for in-flight requests to finish cleanly on EOF before cancelling
	// background watchers. If parent ctx is cancelled, in-flight requests see it.
	wg.Wait()
	sessCancel()
	<-subDone
	return scanner.Err()
}

func (s *Server) handleNotification(req rpcRequest) {
	switch req.Method {
	case "notifications/cancelled":
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(req.Params, &p) == nil && len(p.RequestID) > 0 {
			s.mu.Lock()
			cancel, ok := s.inFlight[string(p.RequestID)]
			s.mu.Unlock()
			if ok {
				cancel()
			}
		}
	case "notifications/initialized":
		// no-op
	}
}

func (s *Server) handleRequestSafe(ctx context.Context, req rpcRequest) {
	defer func() {
		if r := recover(); r != nil {
			s.writeResponse(rpcResponse{
				JSONRPC: jsonrpcVersion,
				ID:      req.ID,
				Error:   &rpcError{Code: -32603, Message: fmt.Sprintf("internal panic: %v", r)},
			})
		}
	}()
	res, rpcErr := s.dispatch(ctx, req)
	s.writeResponse(rpcResponse{
		JSONRPC: jsonrpcVersion,
		ID:      req.ID,
		Result:  res,
		Error:   rpcErr,
	})
}

func (s *Server) dispatch(ctx context.Context, req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return s.handleInitialize(req.Params), nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": s.visibleTools()}, nil
	case "tools/call":
		return s.handleToolsCall(ctx, req.Params)
	case "resources/list":
		return map[string]any{"resources": staticResources()}, nil
	case "resources/templates/list":
		return map[string]any{"resourceTemplates": resourceTemplates()}, nil
	case "resources/read":
		return s.handleResourcesRead(ctx, req.Params)
	case "resources/subscribe":
		return s.handleResourcesSubscribe(ctx, req.Params)
	case "resources/unsubscribe":
		return s.handleResourcesUnsubscribe(req.Params)
	case "prompts/list":
		return map[string]any{"prompts": registeredPrompts()}, nil
	case "prompts/get":
		return s.handlePromptsGet(req.Params)
	case "completion/complete":
		return s.handleCompletionComplete(ctx, req.Params)
	case "logging/setLevel":
		return s.handleSetLogLevel(req.Params)
	case "events/list":
		return s.events.list(), nil
	case "events/poll":
		return s.handleEventsPoll(ctx, req.Params)
	case "events/stream":
		return s.handleEventsStream(ctx, req.Params)
	default:
		return nil, &rpcError{Code: codeMethodNotFound, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}
}

func (s *Server) handleInitialize(params json.RawMessage) map[string]any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	ver := defaultProtocolVersion
	if slices.Contains(supportedProtocolVersions, p.ProtocolVersion) {
		ver = p.ProtocolVersion
	}
	instr := serverInstructions
	if s.readOnly {
		instr += readOnlyInstructions
	}
	return map[string]any{
		"protocolVersion": ver,
		"capabilities": map[string]any{
			"tools":       map[string]any{"listChanged": false},
			"resources":   map[string]any{"subscribe": true, "listChanged": false},
			"prompts":     map[string]any{"listChanged": false},
			"completions": map[string]any{},
			"logging":     map[string]any{},
			"extensions": map[string]any{
				"io.modelcontextprotocol/events": map[string]any{
					"poll":   true,
					"stream": true,
				},
			},
		},
		"serverInfo": map[string]any{
			"name":    "jk",
			"version": s.version,
		},
		"instructions": instr,
	}
}

func (s *Server) handleToolsCall(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
		Meta      struct {
			ProgressToken any `json:"progressToken"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "invalid params: " + err.Error()}
	}
	tool, ok := s.byName[p.Name]
	if !ok {
		return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("unknown tool %q", p.Name)}
	}
	if s.readOnly && !tool.ReadOnly {
		return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("tool %q is disabled in --read-only mode", p.Name)}
	}
	if p.Arguments == nil {
		p.Arguments = map[string]any{}
	}
	cliArgs, stdin, err := tool.BuildArgs(p.Arguments)
	if err != nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: err.Error()}
	}
	if p.Meta.ProgressToken != nil {
		s.emitProgress(p.Meta.ProgressToken, 0, 1, "running "+p.Name)
	}
	s.emitLog("debug", "jk.mcp", map[string]any{"event": "tool_start", "tool": p.Name})
	profile := strArg(p.Arguments, "profile")
	stdout, stderr, code := s.run(ctx, cliArgs, stdin, profile)
	if p.Meta.ProgressToken != nil {
		s.emitProgress(p.Meta.ProgressToken, 1, 1, "completed "+p.Name)
	}

	// Exit code 1 from `failures` or `tests` means failures were found (valid data, not an error).
	isFailureList := (p.Name == "jenkins_failures" || p.Name == "jenkins_tests") && code == 1
	if code != 0 && !isFailureList {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = strings.TrimSpace(stdout)
		}
		if msg == "" {
			msg = fmt.Sprintf("command exited with code %d", code)
		}
		return map[string]any{
			"isError": true,
			"content": []map[string]any{{"type": "text", "text": msg}},
		}, nil
	}

	text := strings.TrimSpace(stdout)
	res := map[string]any{
		"isError": false,
		"content": []map[string]any{{"type": "text", "text": text}},
	}
	if meta := pageMeta(stderr); meta != nil {
		res["_meta"] = meta
	}
	var parsed any
	if json.Unmarshal([]byte(text), &parsed) == nil {
		switch v := parsed.(type) {
		case map[string]any:
			res["structuredContent"] = v
		case []any:
			res["structuredContent"] = map[string]any{"items": v}
		}
	}
	return res, nil
}

func (s *Server) handleResourcesRead(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var p struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(params, &p); err != nil || strings.TrimSpace(p.URI) == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "uri is required"}
	}
	mime, text, err := s.readResource(ctx, p.URI)
	if err != nil {
		return nil, &rpcError{Code: codeResourceFailure, Message: err.Error()}
	}
	return map[string]any{
		"contents": []map[string]any{{
			"uri":      p.URI,
			"mimeType": mime,
			"text":     text,
		}},
	}, nil
}

func (s *Server) handleResourcesSubscribe(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var p struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(params, &p); err != nil || strings.TrimSpace(p.URI) == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "uri is required"}
	}
	s.mu.Lock()
	if _, exists := s.subs[p.URI]; !exists && len(s.subs) >= maxSubscriptions {
		s.mu.Unlock()
		return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("subscription limit (%d) reached", maxSubscriptions)}
	}
	s.mu.Unlock()

	_, text, err := s.readResource(ctx, p.URI)
	if err != nil {
		return nil, &rpcError{Code: codeResourceFailure, Message: err.Error()}
	}
	s.mu.Lock()
	s.subs[p.URI] = hashText(text)
	s.mu.Unlock()
	return map[string]any{}, nil
}

func (s *Server) handleResourcesUnsubscribe(params json.RawMessage) (any, *rpcError) {
	var p struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(params, &p); err != nil || strings.TrimSpace(p.URI) == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "uri is required"}
	}
	s.mu.Lock()
	delete(s.subs, p.URI)
	s.mu.Unlock()
	return map[string]any{}, nil
}

func (s *Server) handlePromptsGet(params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.Name == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "prompt name is required"}
	}
	res, err := getPrompt(p.Name, p.Arguments)
	if err != nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: err.Error()}
	}
	return res, nil
}

func (s *Server) handleSetLogLevel(params json.RawMessage) (any, *rpcError) {
	var p struct {
		Level string `json:"level"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.Level == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "level is required"}
	}
	lvl := strings.ToLower(strings.TrimSpace(p.Level))
	if _, ok := logLevelRank[lvl]; !ok {
		return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("invalid log level %q", p.Level)}
	}
	s.mu.Lock()
	s.logLevel = lvl
	s.mu.Unlock()
	return map[string]any{}, nil
}

func (s *Server) emitProgress(token any, progress, total float64, message string) {
	s.writeNotification(rpcNotification{
		JSONRPC: jsonrpcVersion,
		Method:  "notifications/progress",
		Params: map[string]any{
			"progressToken": token,
			"progress":      progress,
			"total":         total,
			"message":       message,
		},
	})
}

func (s *Server) emitLog(level, logger string, data any) {
	s.mu.Lock()
	minRank := logLevelRank[s.logLevel]
	s.mu.Unlock()
	rank, ok := logLevelRank[level]
	if !ok || rank < minRank {
		return
	}
	s.writeNotification(rpcNotification{
		JSONRPC: jsonrpcVersion,
		Method:  "notifications/message",
		Params: map[string]any{
			"level":  level,
			"logger": logger,
			"data":   data,
		},
	})
}

func (s *Server) handleCompletionComplete(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var p struct {
		Ref struct {
			Type string `json:"type"`
			Name string `json:"name"`
			URI  string `json:"uri"`
		} `json:"ref"`
		Argument struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"argument"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "invalid completion params: " + err.Error()}
	}
	prefix := strings.ToLower(strings.TrimSpace(p.Argument.Value))
	var candidates []string

	switch p.Argument.Name {
	case "job":
		stdout, _, code := s.run(ctx, []string{"jobs", "--json"}, "", "")
		if code == 0 {
			var jobs []struct {
				Name     string `json:"name"`
				FullName string `json:"fullName"`
			}
			if json.Unmarshal([]byte(stdout), &jobs) == nil {
				for _, j := range jobs {
					n := j.FullName
					if n == "" {
						n = j.Name
					}
					if prefix == "" || strings.HasPrefix(strings.ToLower(n), prefix) {
						candidates = append(candidates, n)
					}
				}
			}
		}
	case "profile":
		stdout, _, code := s.run(ctx, []string{"profiles", "--json"}, "", "")
		if code == 0 {
			var profs []struct {
				Name string `json:"name"`
			}
			if json.Unmarshal([]byte(stdout), &profs) == nil {
				for _, pr := range profs {
					if prefix == "" || strings.HasPrefix(strings.ToLower(pr.Name), prefix) {
						candidates = append(candidates, pr.Name)
					}
				}
			}
		}
	case "view":
		stdout, _, code := s.run(ctx, []string{"views", "--json"}, "", "")
		if code == 0 {
			var views []struct {
				Name string `json:"name"`
			}
			if json.Unmarshal([]byte(stdout), &views) == nil {
				for _, v := range views {
					if prefix == "" || strings.HasPrefix(strings.ToLower(v.Name), prefix) {
						candidates = append(candidates, v.Name)
					}
				}
			}
		}
	case "agent":
		stdout, _, code := s.run(ctx, []string{"agents", "--json"}, "", "")
		if code == 0 {
			var agents []struct {
				DisplayName string `json:"displayName"`
			}
			if json.Unmarshal([]byte(stdout), &agents) == nil {
				for _, a := range agents {
					if prefix == "" || strings.HasPrefix(strings.ToLower(a.DisplayName), prefix) {
						candidates = append(candidates, a.DisplayName)
					}
				}
			}
		}
	}
	hasMore := false
	if len(candidates) > 50 {
		candidates = candidates[:50]
		hasMore = true
	}
	if candidates == nil {
		candidates = []string{}
	}
	return map[string]any{
		"completion": map[string]any{
			"values":  candidates,
			"total":   len(candidates),
			"hasMore": hasMore,
		},
	}, nil
}

func (s *Server) handleEventsPoll(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string         `json:"name"`
		Input     map[string]any `json:"input"`
		Cursor    string         `json:"cursor"`
		MaxEvents int            `json:"maxEvents"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.Name == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "event name is required"}
	}
	if p.Input == nil {
		p.Input = map[string]any{}
	}
	res, err := s.events.poll(ctx, p.Name, p.Input, p.Cursor, p.MaxEvents)
	if err != nil {
		return nil, &rpcError{Code: codeResourceFailure, Message: err.Error()}
	}
	return res, nil
}

func (s *Server) handleEventsStream(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string         `json:"name"`
		Input     map[string]any `json:"input"`
		Cursor    string         `json:"cursor"`
		MaxEvents int            `json:"maxEvents"`
		TimeoutMs int            `json:"timeoutMs"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.Name == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "event name is required"}
	}
	if p.Input == nil {
		p.Input = map[string]any{}
	}

	s.mu.Lock()
	if s.activeStreams >= maxConcurrentStreams {
		s.mu.Unlock()
		return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("concurrent events/stream limit (%d) reached", maxConcurrentStreams)}
	}
	s.activeStreams++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.activeStreams--
		s.mu.Unlock()
	}()

	streamCtx := ctx
	var cancel context.CancelFunc
	if p.TimeoutMs > 0 {
		streamCtx, cancel = context.WithTimeout(ctx, time.Duration(p.TimeoutMs)*time.Millisecond)
		defer cancel()
	}

	cursor := p.Cursor
	emitted := 0
	backoff := s.pollInterval
	for {
		res, err := s.events.poll(streamCtx, p.Name, p.Input, cursor, 0)
		if err != nil {
			if streamCtx.Err() != nil {
				return eventsStreamResult{Cursor: cursor, EventCount: emitted}, nil
			}
			backoff = nextBackoff(backoff, s.pollInterval, true)
		} else {
			backoff = nextBackoff(backoff, s.pollInterval, false)
			cursor = res.Cursor
			for _, ev := range res.Events {
				s.writeNotification(rpcNotification{
					JSONRPC: jsonrpcVersion,
					Method:  "notifications/events/event",
					Params:  ev,
				})
				emitted++
				if p.MaxEvents > 0 && emitted >= p.MaxEvents {
					return eventsStreamResult{Cursor: cursor, EventCount: emitted}, nil
				}
			}
		}

		timer := time.NewTimer(backoff)
		select {
		case <-streamCtx.Done():
			timer.Stop()
			return eventsStreamResult{Cursor: cursor, EventCount: emitted}, nil
		case <-timer.C:
		}
	}
}

func (s *Server) watchSubscriptions(ctx context.Context) {
	backoff := s.pollInterval
	for {
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		s.mu.Lock()
		uris := make([]string, 0, len(s.subs))
		for u := range s.subs {
			uris = append(uris, u)
		}
		s.mu.Unlock()
		if len(uris) == 0 {
			backoff = s.pollInterval
			continue
		}

		anyErr := false
		for _, uri := range uris {
			if ctx.Err() != nil {
				return
			}
			_, text, err := s.readResource(ctx, uri)
			if err != nil {
				anyErr = true
				continue
			}
			h := hashText(text)
			s.mu.Lock()
			prev, ok := s.subs[uri]
			if ok && prev != h {
				s.subs[uri] = h
				s.mu.Unlock()
				s.writeNotification(rpcNotification{
					JSONRPC: jsonrpcVersion,
					Method:  "notifications/resources/updated",
					Params:  map[string]any{"uri": uri},
				})
			} else {
				s.mu.Unlock()
			}
		}
		backoff = nextBackoff(backoff, s.pollInterval, anyErr)
	}
}

// nextBackoff doubles the wait after a failed poll, capped at maxPollBackoff,
// and returns base after a clean poll.
func nextBackoff(cur, base time.Duration, failed bool) time.Duration {
	if !failed {
		return base
	}
	if cur*2 > maxPollBackoff {
		return maxPollBackoff
	}
	return cur * 2
}

func hashText(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (s *Server) writeResponse(resp rpcResponse) {
	b, err := json.Marshal(resp)
	if err != nil {
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.writer != nil {
		_, _ = fmt.Fprintf(s.writer, "%s\n", b)
	}
}

func (s *Server) writeNotification(n rpcNotification) {
	b, err := json.Marshal(n)
	if err != nil {
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.writer != nil {
		_, _ = fmt.Fprintf(s.writer, "%s\n", b)
	}
}
