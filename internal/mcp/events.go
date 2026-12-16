package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultEventPollInterval = 30 * time.Second
	cursorVersion            = 1
	maxSeenIDs               = 200

	eventBuildStarted   = "jenkins.build.started"
	eventBuildCompleted = "jenkins.build.completed"
	eventBuildFailed    = "jenkins.build.failed"
	eventStageUpdated   = "jenkins.build.stage_updated"
	eventInputRequired  = "jenkins.input.required"
	eventQueueUpdated   = "jenkins.queue.updated"
)

type eventTypeSpec struct {
	Name          string     `json:"name"`
	Title         string     `json:"title,omitempty"`
	Description   string     `json:"description"`
	Delivery      []string   `json:"delivery"`
	InputSchema   jsonSchema `json:"inputSchema"`
	PayloadSchema jsonSchema `json:"payloadSchema"`
}

type eventsListResult struct {
	ResultType string          `json:"resultType"`
	EventTypes []eventTypeSpec `json:"eventTypes"`
}

type eventOccurrence struct {
	EventID   string         `json:"eventId"`
	Name      string         `json:"name"`
	Timestamp string         `json:"timestamp"`
	Cursor    string         `json:"cursor"`
	Data      map[string]any `json:"data"`
}

type eventsPollResult struct {
	Events    []eventOccurrence `json:"events"`
	Cursor    string            `json:"cursor"`
	Truncated bool              `json:"truncated"`
}

type eventsStreamResult struct {
	Cursor     string `json:"cursor"`
	EventCount int    `json:"eventCount"`
	Truncated  bool   `json:"truncated"`
}

type eventCursor struct {
	V            int               `json:"v"`
	Type         string            `json:"t"`
	Target       string            `json:"target,omitempty"`
	LastBuildNum int               `json:"lastBuildNum,omitempty"`
	Building     *bool             `json:"building,omitempty"`
	Result       string            `json:"result,omitempty"`
	Stages       map[string]string `json:"stages,omitempty"`
	SeenInputs   []string          `json:"seenInputs,omitempty"`
}

type eventEngine struct {
	run          Runner
	pollInterval time.Duration
	now          func() time.Time
	specs        []eventTypeSpec
	byName       map[string]eventTypeSpec
}

func newEventEngine(run Runner, pollInterval time.Duration, now func() time.Time) *eventEngine {
	if run == nil {
		run = func(context.Context, []string, string, string) (string, string, int) {
			return "", "runner not configured", 70
		}
	}
	if pollInterval <= 0 {
		pollInterval = defaultEventPollInterval
	}
	if now == nil {
		now = time.Now
	}
	specs := registeredEventTypes()
	byName := make(map[string]eventTypeSpec, len(specs))
	for _, s := range specs {
		byName[s.Name] = s
	}
	return &eventEngine{
		run:          run,
		pollInterval: pollInterval,
		now:          now,
		specs:        specs,
		byName:       byName,
	}
}

func registeredEventTypes() []eventTypeSpec {
	return []eventTypeSpec{
		{
			Name:        eventBuildStarted,
			Title:       "Jenkins Build Started",
			Description: "Emitted when a new build number appears on a Jenkins job (1 HTTP request per poll).",
			Delivery:    []string{"poll", "push"},
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"job": {Type: "string", Description: "Job URL or pipeline locator"},
				}),
				Required: []string{"job"},
			},
			PayloadSchema: jsonSchema{
				Type: "object",
				Properties: map[string]schemaProp{
					"job":          {Type: "string"},
					"build_number": {Type: "integer"},
					"state":        {Type: "string"},
					"result":       {Type: "string"},
					"url":          {Type: "string"},
				},
			},
		},
		{
			Name:        eventBuildCompleted,
			Title:       "Jenkins Build Completed",
			Description: "Emitted when a watched build (or a job's latest build) reaches a terminal result (SUCCESS, FAILURE, UNSTABLE, ABORTED).",
			Delivery:    []string{"poll", "push"},
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build": {Type: "string", Description: "Specific build URL or locator (provide build or job)"},
					"job":   {Type: "string", Description: "Job URL or locator to watch for newly completed builds"},
				}),
			},
			PayloadSchema: jsonSchema{
				Type: "object",
				Properties: map[string]schemaProp{
					"target":       {Type: "string"},
					"build_number": {Type: "integer"},
					"result":       {Type: "string"},
					"duration_ms":  {Type: "integer"},
					"url":          {Type: "string"},
				},
			},
		},
		{
			Name:        eventBuildFailed,
			Title:       "Jenkins Build Failed",
			Description: "Emitted when a job produces a new FAILURE or UNSTABLE build (1 HTTP request per poll).",
			Delivery:    []string{"poll", "push"},
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"job": {Type: "string", Description: "Job URL or pipeline locator"},
				}),
				Required: []string{"job"},
			},
			PayloadSchema: jsonSchema{
				Type: "object",
				Properties: map[string]schemaProp{
					"job":          {Type: "string"},
					"build_number": {Type: "integer"},
					"result":       {Type: "string"},
					"url":          {Type: "string"},
				},
			},
		},
		{
			Name:        eventStageUpdated,
			Title:       "Jenkins Pipeline Stage Updated",
			Description: "Emitted when any stage of a running pipeline build changes status via /wfapi/describe (1 HTTP request per poll).",
			Delivery:    []string{"poll", "push"},
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build": {Type: "string", Description: "Build URL or pipeline locator"},
				}),
				Required: []string{"build"},
			},
			PayloadSchema: jsonSchema{
				Type: "object",
				Properties: map[string]schemaProp{
					"build":           {Type: "string"},
					"stage_id":        {Type: "string"},
					"stage_name":      {Type: "string"},
					"status":          {Type: "string"},
					"previous_status": {Type: "string"},
					"duration_ms":     {Type: "integer"},
				},
			},
		},
		{
			Name:        eventInputRequired,
			Title:       "Jenkins Manual Input Required",
			Description: "Emitted when a pipeline build pauses waiting for a manual input approval (/wfapi/pendingInputActions).",
			Delivery:    []string{"poll", "push"},
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build": {Type: "string", Description: "Build URL or pipeline locator"},
				}),
				Required: []string{"build"},
			},
			PayloadSchema: jsonSchema{
				Type: "object",
				Properties: map[string]schemaProp{
					"build":       {Type: "string"},
					"input_id":    {Type: "string"},
					"message":     {Type: "string"},
					"proceed_url": {Type: "string"},
					"abort_url":   {Type: "string"},
				},
			},
		},
		{
			Name:        eventQueueUpdated,
			Title:       "Jenkins Build Queue Updated",
			Description: "Emitted when new items enter the Jenkins build queue (1 HTTP request per poll).",
			Delivery:    []string{"poll", "push"},
			InputSchema: jsonSchema{
				Type:       "object",
				Properties: withProfileProp(map[string]schemaProp{}),
			},
			PayloadSchema: jsonSchema{
				Type: "object",
				Properties: map[string]schemaProp{
					"queue_id": {Type: "integer"},
					"task":     {Type: "string"},
					"why":      {Type: "string"},
					"blocked":  {Type: "boolean"},
					"stuck":    {Type: "boolean"},
				},
			},
		},
	}
}

func encodeCursor(c eventCursor) string {
	c.V = cursorVersion
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(raw string, expectedType string) (*eventCursor, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid cursor encoding: %w", err)
	}
	var c eventCursor
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("invalid cursor payload: %w", err)
	}
	if c.V != cursorVersion || c.Type != expectedType {
		return nil, fmt.Errorf("cursor mismatch for event type %q", expectedType)
	}
	return &c, nil
}

func stableEventID(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return "evt_" + hex.EncodeToString(h.Sum(nil))[:16]
}

func (e *eventEngine) list() eventsListResult {
	return eventsListResult{
		ResultType: "events",
		EventTypes: e.specs,
	}
}

func (e *eventEngine) poll(ctx context.Context, name string, input map[string]any, rawCursor string, maxEvents int) (eventsPollResult, error) {
	if _, ok := e.byName[name]; !ok {
		return eventsPollResult{}, fmt.Errorf("unknown event type %q", name)
	}
	prev, err := decodeCursor(rawCursor, name)
	if err != nil {
		return eventsPollResult{}, err
	}
	profile := strArg(input, "profile")
	ts := e.now().UTC().Format(time.RFC3339)

	var (
		events []eventOccurrence
		next   eventCursor
	)
	switch name {
	case eventBuildStarted, eventBuildFailed:
		events, next, err = e.pollJobBuilds(ctx, name, strArg(input, "job"), profile, prev, ts)
	case eventBuildCompleted:
		if b := strArg(input, "build"); b != "" {
			events, next, err = e.pollSingleBuildCompleted(ctx, b, profile, prev, ts)
		} else {
			events, next, err = e.pollJobBuilds(ctx, name, strArg(input, "job"), profile, prev, ts)
		}
	case eventStageUpdated:
		events, next, err = e.pollStages(ctx, strArg(input, "build"), profile, prev, ts)
	case eventInputRequired:
		events, next, err = e.pollInputs(ctx, strArg(input, "build"), profile, prev, ts)
	case eventQueueUpdated:
		events, next, err = e.pollQueue(ctx, profile, prev, ts)
	}
	if err != nil {
		return eventsPollResult{}, err
	}

	truncated := false
	if maxEvents > 0 && len(events) > maxEvents {
		events = events[:maxEvents]
		truncated = true
	}
	if events == nil {
		events = []eventOccurrence{}
	}
	cursorStr := encodeCursor(next)
	for i := range events {
		events[i].Cursor = cursorStr
	}
	return eventsPollResult{
		Events:    events,
		Cursor:    cursorStr,
		Truncated: truncated,
	}, nil
}

func (e *eventEngine) pollJobBuilds(ctx context.Context, eventName, job, profile string, prev *eventCursor, ts string) ([]eventOccurrence, eventCursor, error) {
	if job == "" {
		return nil, eventCursor{}, fmt.Errorf("job is required for %s", eventName)
	}
	stdout, stderr, code := e.run(ctx, []string{"builds", "--json", "--limit", "10", job}, "", profile)
	if code != 0 {
		return nil, eventCursor{}, fmt.Errorf("poll %s failed (exit %d): %s", eventName, code, strings.TrimSpace(stderr))
	}
	var builds []struct {
		ID               string   `json:"id"`
		Result           *string  `json:"result"`
		State            *string  `json:"state"`
		DurationInMillis *float64 `json:"durationInMillis"`
		URL              string   `json:"url"`
	}
	if err := json.Unmarshal([]byte(stdout), &builds); err != nil {
		return nil, eventCursor{}, fmt.Errorf("parse builds output: %w", err)
	}

	type parsedBuild struct {
		num      int
		state    string
		result   string
		duration int64
		url      string
	}
	parsed := make([]parsedBuild, 0, len(builds))
	maxNum := 0
	for _, b := range builds {
		n, err := strconv.Atoi(b.ID)
		if err != nil {
			continue
		}
		pb := parsedBuild{num: n, url: b.URL}
		if b.State != nil {
			pb.state = *b.State
		}
		if b.Result != nil {
			pb.result = *b.Result
		}
		if b.DurationInMillis != nil {
			pb.duration = int64(*b.DurationInMillis)
		}
		parsed = append(parsed, pb)
		if n > maxNum {
			maxNum = n
		}
	}
	sort.Slice(parsed, func(i, j int) bool { return parsed[i].num < parsed[j].num })

	next := eventCursor{Type: eventName, Target: job, LastBuildNum: maxNum}
	if prev == nil {
		// Baseline poll: establish cursor without replaying historical builds.
		return nil, next, nil
	}
	if prev.LastBuildNum > next.LastBuildNum {
		next.LastBuildNum = prev.LastBuildNum
	}

	var out []eventOccurrence
	for _, b := range parsed {
		if b.num <= prev.LastBuildNum {
			continue
		}
		switch eventName {
		case eventBuildStarted:
			out = append(out, eventOccurrence{
				EventID:   stableEventID(eventName, job, strconv.Itoa(b.num)),
				Name:      eventName,
				Timestamp: ts,
				Data: map[string]any{
					"job":          job,
					"build_number": b.num,
					"state":        b.state,
					"result":       b.result,
					"url":          b.url,
				},
			})
		case eventBuildCompleted:
			if b.result != "" && b.result != "UNKNOWN" {
				out = append(out, eventOccurrence{
					EventID:   stableEventID(eventName, job, strconv.Itoa(b.num), b.result),
					Name:      eventName,
					Timestamp: ts,
					Data: map[string]any{
						"target":       job,
						"build_number": b.num,
						"result":       b.result,
						"duration_ms":  b.duration,
						"url":          b.url,
					},
				})
			} else if b.num == maxNum {
				// Don't advance past an in-progress build so we still emit on completion.
				next.LastBuildNum = b.num - 1
			}
		case eventBuildFailed:
			if b.result == "FAILURE" || b.result == "UNSTABLE" {
				out = append(out, eventOccurrence{
					EventID:   stableEventID(eventName, job, strconv.Itoa(b.num), b.result),
					Name:      eventName,
					Timestamp: ts,
					Data: map[string]any{
						"job":          job,
						"build_number": b.num,
						"result":       b.result,
						"url":          b.url,
					},
				})
			} else if b.result == "" || b.result == "UNKNOWN" {
				if b.num-1 < next.LastBuildNum {
					next.LastBuildNum = b.num - 1
				}
			}
		}
	}
	return out, next, nil
}

func (e *eventEngine) pollSingleBuildCompleted(ctx context.Context, build, profile string, prev *eventCursor, ts string) ([]eventOccurrence, eventCursor, error) {
	stdout, stderr, code := e.run(ctx, []string{"build", "--info", "--json", build}, "", profile)
	if code != 0 {
		return nil, eventCursor{}, fmt.Errorf("poll %s failed (exit %d): %s", eventBuildCompleted, code, strings.TrimSpace(stderr))
	}
	var info struct {
		Number   int    `json:"number"`
		URL      string `json:"url"`
		Building bool   `json:"building"`
		Result   string `json:"result"`
		Duration int64  `json:"duration"`
	}
	if err := json.Unmarshal([]byte(stdout), &info); err != nil {
		return nil, eventCursor{}, fmt.Errorf("parse build info: %w", err)
	}
	bval := info.Building
	next := eventCursor{
		Type:         eventBuildCompleted,
		Target:       build,
		LastBuildNum: info.Number,
		Building:     &bval,
		Result:       info.Result,
	}
	if prev == nil {
		return nil, next, nil
	}
	if !info.Building && info.Result != "" && (prev.Result == "" || (prev.Building != nil && *prev.Building)) {
		return []eventOccurrence{{
			EventID:   stableEventID(eventBuildCompleted, build, info.Result),
			Name:      eventBuildCompleted,
			Timestamp: ts,
			Data: map[string]any{
				"target":       build,
				"build_number": info.Number,
				"result":       info.Result,
				"duration_ms":  info.Duration,
				"url":          info.URL,
			},
		}}, next, nil
	}
	return nil, next, nil
}

func (e *eventEngine) pollStages(ctx context.Context, build, profile string, prev *eventCursor, ts string) ([]eventOccurrence, eventCursor, error) {
	if build == "" {
		return nil, eventCursor{}, fmt.Errorf("build is required for %s", eventStageUpdated)
	}
	stdout, stderr, code := e.run(ctx, []string{"stages", "--json", build}, "", profile)
	if code != 0 {
		return nil, eventCursor{}, fmt.Errorf("poll %s failed (exit %d): %s", eventStageUpdated, code, strings.TrimSpace(stderr))
	}
	var run struct {
		Stages []struct {
			ID             string `json:"id"`
			Name           string `json:"name"`
			Status         string `json:"status"`
			DurationMillis int64  `json:"durationMillis"`
		} `json:"stages"`
	}
	if err := json.Unmarshal([]byte(stdout), &run); err != nil {
		return nil, eventCursor{}, fmt.Errorf("parse stages output: %w", err)
	}
	stageMap := make(map[string]string, len(run.Stages))
	for _, st := range run.Stages {
		stageMap[st.ID] = st.Status
	}
	next := eventCursor{Type: eventStageUpdated, Target: build, Stages: stageMap}
	if prev == nil {
		return nil, next, nil
	}
	var out []eventOccurrence
	for _, st := range run.Stages {
		prevStatus := prev.Stages[st.ID]
		if prevStatus != st.Status {
			out = append(out, eventOccurrence{
				EventID:   stableEventID(eventStageUpdated, build, st.ID, st.Status),
				Name:      eventStageUpdated,
				Timestamp: ts,
				Data: map[string]any{
					"build":           build,
					"stage_id":        st.ID,
					"stage_name":      st.Name,
					"status":          st.Status,
					"previous_status": prevStatus,
					"duration_ms":     st.DurationMillis,
				},
			})
		}
	}
	return out, next, nil
}

func (e *eventEngine) pollInputs(ctx context.Context, build, profile string, prev *eventCursor, ts string) ([]eventOccurrence, eventCursor, error) {
	if build == "" {
		return nil, eventCursor{}, fmt.Errorf("build is required for %s", eventInputRequired)
	}
	stdout, stderr, code := e.run(ctx, []string{"input", "--json", build}, "", profile)
	if code != 0 {
		return nil, eventCursor{}, fmt.Errorf("poll %s failed (exit %d): %s", eventInputRequired, code, strings.TrimSpace(stderr))
	}
	var inputs []struct {
		ID         string `json:"id"`
		Message    string `json:"message"`
		ProceedURL string `json:"proceedUrl"`
		AbortURL   string `json:"abortUrl"`
	}
	if err := json.Unmarshal([]byte(stdout), &inputs); err != nil {
		return nil, eventCursor{}, fmt.Errorf("parse pending inputs: %w", err)
	}

	seenSet := map[string]bool{}
	var seenList []string
	if prev != nil {
		for _, id := range prev.SeenInputs {
			seenSet[id] = true
			seenList = append(seenList, id)
		}
	}
	var out []eventOccurrence
	for _, in := range inputs {
		if !seenSet[in.ID] {
			seenSet[in.ID] = true
			seenList = append(seenList, in.ID)
			if prev != nil {
				out = append(out, eventOccurrence{
					EventID:   stableEventID(eventInputRequired, build, in.ID),
					Name:      eventInputRequired,
					Timestamp: ts,
					Data: map[string]any{
						"build":       build,
						"input_id":    in.ID,
						"message":     in.Message,
						"proceed_url": in.ProceedURL,
						"abort_url":   in.AbortURL,
					},
				})
			}
		}
	}
	if len(seenList) > maxSeenIDs {
		seenList = seenList[len(seenList)-maxSeenIDs:]
	}
	next := eventCursor{Type: eventInputRequired, Target: build, SeenInputs: seenList}
	return out, next, nil
}

func (e *eventEngine) pollQueue(ctx context.Context, profile string, prev *eventCursor, ts string) ([]eventOccurrence, eventCursor, error) {
	stdout, stderr, code := e.run(ctx, []string{"queue", "--json"}, "", profile)
	if code != 0 {
		return nil, eventCursor{}, fmt.Errorf("poll %s failed (exit %d): %s", eventQueueUpdated, code, strings.TrimSpace(stderr))
	}
	var items []struct {
		ID      int    `json:"id"`
		Blocked bool   `json:"blocked"`
		Stuck   bool   `json:"stuck"`
		Why     string `json:"why"`
		Task    struct {
			Name string `json:"name"`
		} `json:"task"`
	}
	if err := json.Unmarshal([]byte(stdout), &items); err != nil {
		return nil, eventCursor{}, fmt.Errorf("parse queue output: %w", err)
	}
	seenSet := map[string]bool{}
	var seenList []string
	if prev != nil {
		for _, id := range prev.SeenInputs {
			seenSet[id] = true
			seenList = append(seenList, id)
		}
	}
	var out []eventOccurrence
	for _, it := range items {
		idStr := strconv.Itoa(it.ID)
		if !seenSet[idStr] {
			seenSet[idStr] = true
			seenList = append(seenList, idStr)
			if prev != nil {
				out = append(out, eventOccurrence{
					EventID:   stableEventID(eventQueueUpdated, idStr),
					Name:      eventQueueUpdated,
					Timestamp: ts,
					Data: map[string]any{
						"queue_id": it.ID,
						"task":     it.Task.Name,
						"why":      it.Why,
						"blocked":  it.Blocked,
						"stuck":    it.Stuck,
					},
				})
			}
		}
	}
	if len(seenList) > maxSeenIDs {
		seenList = seenList[len(seenList)-maxSeenIDs:]
	}
	return out, eventCursor{Type: eventQueueUpdated, SeenInputs: seenList}, nil
}
