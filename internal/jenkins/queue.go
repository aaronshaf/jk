package jenkins

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
)

// Queue lists all items currently in the Jenkins build queue.
func (o *Operations) Queue(ctx context.Context) ([]QueueItem, error) {
	const tree = "items[id,blocked,buildable,stuck,cancelled,why,inQueueSince,task[name,url,color],executable[number,url]]"
	data, err := o.Client.GetJSON(ctx, "/queue/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Items []QueueItem `json:"items"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid queue response: %v", err)
	}
	if payload.Items == nil {
		return []QueueItem{}, nil
	}
	return payload.Items, nil
}

// QueueItem fetches a single queue item by ID.
func (o *Operations) QueueItem(ctx context.Context, id int) (*QueueItem, error) {
	if id <= 0 {
		return nil, apperr.New(apperr.KindUsage, "Queue item ID must be a positive integer")
	}
	data, err := o.Client.GetJSON(ctx, fmt.Sprintf("/queue/item/%d/api/json", id))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Queue item not found: %d", id)
		}
		return nil, err
	}
	var item QueueItem
	if err := json.Unmarshal(data, &item); err != nil {
		return nil, validationError("invalid queue item response: %v", err)
	}
	return &item, nil
}

// CancelQueueItem cancels a queued build by queue item ID.
func (o *Operations) CancelQueueItem(ctx context.Context, id int) error {
	if id <= 0 {
		return apperr.New(apperr.KindUsage, "Queue item ID must be a positive integer")
	}
	_, err := o.Client.PostForm(ctx, fmt.Sprintf("/queue/cancelItem?id=%d", id), nil)
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "Queue item not found: %d", id)
	}
	return err
}

// WaitForQueueBuild waits until a queue item is assigned a build number, and
// optionally waits until that build finishes.
func (o *Operations) WaitForQueueBuild(ctx context.Context, queueID int, waitComplete bool, pollInterval time.Duration) (*BuildInfo, error) {
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}
	var execRef *BuildRef
	for {
		item, err := o.QueueItem(ctx, queueID)
		if err != nil {
			return nil, err
		}
		if item.Cancelled {
			return nil, apperr.New(apperr.KindNetwork, "Queue item %d was cancelled", queueID)
		}
		if item.Executable != nil && item.Executable.Number > 0 {
			execRef = item.Executable
			break
		}
		if err := sleepContext(ctx, pollInterval); err != nil {
			return nil, err
		}
	}
	info, err := o.BuildInfo(ctx, execRef.URL)
	if err != nil || !waitComplete {
		return info, err
	}
	for info.Building || info.Result == "" {
		if err := sleepContext(ctx, pollInterval); err != nil {
			return nil, err
		}
		info, err = o.BuildInfo(ctx, execRef.URL)
		if err != nil {
			return nil, err
		}
	}
	return info, nil
}

// QueueItem represents one entry in the Jenkins build queue.
type QueueItem struct {
	ID           int    `json:"id"`
	Blocked      bool   `json:"blocked"`
	Buildable    bool   `json:"buildable"`
	Stuck        bool   `json:"stuck"`
	Cancelled    bool   `json:"cancelled,omitempty"`
	Why          string `json:"why,omitempty"`
	InQueueSince int64  `json:"inQueueSince,omitempty"`
	Task         struct {
		Name  string `json:"name"`
		URL   string `json:"url"`
		Color string `json:"color,omitempty"`
	} `json:"task"`
	Executable *BuildRef `json:"executable,omitempty"`
}
