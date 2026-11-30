package jenkins

import (
	"encoding/json"
	"fmt"

	"github.com/aaronshaf/jk/internal/apperr"
)

var validResults = map[string]bool{"SUCCESS": true, "FAILURE": true, "UNSTABLE": true, "ABORTED": true, "NOT_BUILT": true, "UNKNOWN": true}
var validStates = map[string]bool{"FINISHED": true, "RUNNING": true, "QUEUED": true, "PAUSED": true, "SKIPPED": true, "NOT_BUILT": true}

// Action is a node action; only its link matters (sub-build traversal).
type Action struct {
	Link *struct {
		Href string `json:"href"`
	} `json:"link"`
}

// BuildNode is one stage or step of a build.
type BuildNode struct {
	ID               string   `json:"id"`
	DisplayName      string   `json:"displayName"`
	Result           *string  `json:"result"`
	State            *string  `json:"state"`
	StartTime        *string  `json:"startTime"`
	DurationInMillis *float64 `json:"durationInMillis"`
	Actions          []Action `json:"actions"`
}

// BuildSummary is one entry of a job's run list.
type BuildSummary struct {
	ID               string   `json:"id"`
	Result           *string  `json:"result"`
	State            *string  `json:"state"`
	StartTime        *string  `json:"startTime"`
	DurationInMillis *float64 `json:"durationInMillis"`
	RunSummary       *string  `json:"runSummary"`
	Links            struct {
		Self struct {
			Href string `json:"href"`
		} `json:"self"`
	} `json:"_links"`
	ChangeSet []struct {
		CommitID string `json:"commitId"`
		Msg      string `json:"msg"`
	} `json:"changeSet"`
	Causes []struct {
		ShortDescription string `json:"shortDescription"`
	} `json:"causes"`
}

// FailureReport is a failed node, optionally with console output.
type FailureReport struct {
	Pipeline      string  `json:"pipeline"`
	BuildNumber   int     `json:"buildNumber"`
	NodeID        string  `json:"nodeId"`
	DisplayName   string  `json:"displayName"`
	Result        string  `json:"result"`
	URL           string  `json:"url"`
	ConsoleOutput *string `json:"consoleOutput,omitempty"`
}

func validationError(format string, args ...any) error {
	return apperr.New(apperr.KindValidation, "Failed to validate Jenkins API response: "+format, args...)
}

func checkEnum(field string, v *string, allowed map[string]bool) error {
	if v != nil && !allowed[*v] {
		return validationError("%s has unexpected value %q", field, *v)
	}
	return nil
}

// DecodeNodes parses and validates a /nodes/ response.
func DecodeNodes(data []byte) ([]BuildNode, error) {
	var nodes []BuildNode
	dec := json.NewDecoder(bytesReader(data))
	if err := dec.Decode(&nodes); err != nil {
		return nil, validationError("%v", err)
	}
	if nodes == nil {
		return nil, validationError("expected an array of nodes")
	}
	for i, n := range nodes {
		if n.ID == "" {
			return nil, validationError("nodes[%d].id is required", i)
		}
		if err := checkEnum(fmt.Sprintf("nodes[%d].result", i), n.Result, validResults); err != nil {
			return nil, err
		}
		if err := checkEnum(fmt.Sprintf("nodes[%d].state", i), n.State, validStates); err != nil {
			return nil, err
		}
	}
	return nodes, nil
}

// DecodeRuns parses and validates a /runs/ response.
func DecodeRuns(data []byte) ([]BuildSummary, error) {
	var runs []BuildSummary
	if err := json.NewDecoder(bytesReader(data)).Decode(&runs); err != nil {
		return nil, validationError("%v", err)
	}
	if runs == nil {
		return nil, validationError("expected an array of runs")
	}
	for i, r := range runs {
		if r.ID == "" {
			return nil, validationError("runs[%d].id is required", i)
		}
		if r.Links.Self.Href == "" {
			return nil, validationError("runs[%d]._links.self.href is required", i)
		}
		if err := checkEnum(fmt.Sprintf("runs[%d].result", i), r.Result, validResults); err != nil {
			return nil, err
		}
		if err := checkEnum(fmt.Sprintf("runs[%d].state", i), r.State, validStates); err != nil {
			return nil, err
		}
	}
	return runs, nil
}
