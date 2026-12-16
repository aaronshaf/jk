package jenkins

import "net/http"

// RawResponse is the outcome of a raw authenticated Jenkins API request.
type RawResponse struct {
	Status      int         `json:"status"`
	ContentType string      `json:"contentType,omitempty"`
	Location    string      `json:"location,omitempty"`
	Headers     http.Header `json:"-"`
	Body        []byte      `json:"-"`
}

// JobEntry describes one job or folder in a Jenkins job listing.
type JobEntry struct {
	Name        string `json:"name"`
	FullName    string `json:"fullName,omitempty"`
	URL         string `json:"url"`
	Color       string `json:"color,omitempty"`
	Class       string `json:"_class,omitempty"`
	Description string `json:"description,omitempty"`
}

// ParameterDefinition describes a configured build parameter on a job.
type ParameterDefinition struct {
	Name        string   `json:"name"`
	Type        string   `json:"type,omitempty"`
	Description string   `json:"description,omitempty"`
	Default     any      `json:"default,omitempty"`
	Choices     []string `json:"choices,omitempty"`
}

// BuildRef is a lightweight reference to a specific build number and URL.
type BuildRef struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
}

// JobDetail is the classic Jenkins metadata for a job or pipeline.
type JobDetail struct {
	Name                string                `json:"name"`
	FullName            string                `json:"fullName,omitempty"`
	URL                 string                `json:"url"`
	Description         string                `json:"description,omitempty"`
	Buildable           bool                  `json:"buildable"`
	Color               string                `json:"color,omitempty"`
	InQueue             bool                  `json:"inQueue"`
	NextBuildNumber     int                   `json:"nextBuildNumber,omitempty"`
	LastBuild           *BuildRef             `json:"lastBuild,omitempty"`
	LastSuccessfulBuild *BuildRef             `json:"lastSuccessfulBuild,omitempty"`
	LastFailedBuild     *BuildRef             `json:"lastFailedBuild,omitempty"`
	Parameters          []ParameterDefinition `json:"parameters,omitempty"`
}

// TriggerResult is returned when a new build is enqueued.
type TriggerResult struct {
	Job         string `json:"job"`
	QueueID     int    `json:"queueId,omitempty"`
	QueueURL    string `json:"queueUrl,omitempty"`
	BuildNumber int    `json:"buildNumber,omitempty"`
	BuildURL    string `json:"buildUrl,omitempty"`
	Result      string `json:"result,omitempty"`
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

// Artifact is a file archived by a build.
type Artifact struct {
	FileName     string `json:"fileName"`
	RelativePath string `json:"relativePath"`
}

// BuildParameter is a parameter value used in a build.
type BuildParameter struct {
	Name  string `json:"name"`
	Value any    `json:"value,omitempty"`
}

// BuildInfo is the classic Jenkins build detail (/api/json).
type BuildInfo struct {
	Number            int              `json:"number"`
	DisplayName       string           `json:"displayName,omitempty"`
	FullDisplayName   string           `json:"fullDisplayName,omitempty"`
	URL               string           `json:"url"`
	Building          bool             `json:"building"`
	Result            string           `json:"result,omitempty"`
	Duration          int64            `json:"duration"`
	EstimatedDuration int64            `json:"estimatedDuration,omitempty"`
	Timestamp         int64            `json:"timestamp"`
	Description       string           `json:"description,omitempty"`
	KeepLog           bool             `json:"keepLog"`
	Artifacts         []Artifact       `json:"artifacts,omitempty"`
	Causes            []string         `json:"causes,omitempty"`
	Parameters        []BuildParameter `json:"parameters,omitempty"`
}

// ProgressiveText is one chunk from /logText/progressiveText.
type ProgressiveText struct {
	Text      string `json:"text"`
	NextStart int64  `json:"nextStart"`
	MoreData  bool   `json:"moreData"`
}

// TestCase is a single JUnit/xUnit test result.
type TestCase struct {
	ClassName       string  `json:"className"`
	Name            string  `json:"name"`
	Status          string  `json:"status"`
	Duration        float64 `json:"duration"`
	Age             int     `json:"age"`
	ErrorDetails    string  `json:"errorDetails,omitempty"`
	ErrorStackTrace string  `json:"errorStackTrace,omitempty"`
}

// TestSuite is a JUnit/xUnit test suite.
type TestSuite struct {
	Name     string     `json:"name"`
	Duration float64    `json:"duration"`
	Cases    []TestCase `json:"cases"`
}

// TestReport is the Jenkins /testReport/api/json payload.
type TestReport struct {
	FailCount int         `json:"failCount"`
	PassCount int         `json:"passCount"`
	SkipCount int         `json:"skipCount"`
	Duration  float64     `json:"duration"`
	Suites    []TestSuite `json:"suites"`
}

// WFAPIStage is a pipeline stage from /wfapi/describe.
type WFAPIStage struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Status              string `json:"status"`
	StartTimeMillis     int64  `json:"startTimeMillis"`
	DurationMillis      int64  `json:"durationMillis"`
	PauseDurationMillis int64  `json:"pauseDurationMillis,omitempty"`
}

// WFAPIRun is the pipeline run summary from /wfapi/describe.
type WFAPIRun struct {
	ID                  string       `json:"id"`
	Name                string       `json:"name"`
	Status              string       `json:"status"`
	StartTimeMillis     int64        `json:"startTimeMillis"`
	EndTimeMillis       int64        `json:"endTimeMillis"`
	DurationMillis      int64        `json:"durationMillis"`
	QueueDurationMillis int64        `json:"queueDurationMillis,omitempty"`
	PauseDurationMillis int64        `json:"pauseDurationMillis,omitempty"`
	Stages              []WFAPIStage `json:"stages"`
}

// PendingInput represents a paused pipeline input step (/wfapi/pendingInputActions).
type PendingInput struct {
	ID         string `json:"id"`
	Message    string `json:"message"`
	ProceedURL string `json:"proceedUrl,omitempty"`
	AbortURL   string `json:"abortUrl,omitempty"`
	Submitter  string `json:"submitter,omitempty"`
}

// AgentInfo describes a Jenkins controller/agent node (/computer/api/json).
type AgentInfo struct {
	DisplayName        string   `json:"displayName"`
	Offline            bool     `json:"offline"`
	TemporarilyOffline bool     `json:"temporarilyOffline"`
	OfflineCauseReason string   `json:"offlineCauseReason,omitempty"`
	Idle               bool     `json:"idle"`
	NumExecutors       int      `json:"numExecutors"`
	Labels             []string `json:"labels,omitempty"`
}

// ViewInfo describes a Jenkins view (/api/json?tree=views[...]).
type ViewInfo struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}

// PluginInfo describes an installed Jenkins plugin.
type PluginInfo struct {
	ShortName string `json:"shortName"`
	LongName  string `json:"longName,omitempty"`
	Version   string `json:"version"`
	Active    bool   `json:"active"`
	Enabled   bool   `json:"enabled"`
	HasUpdate bool   `json:"hasUpdate"`
}

// ServerInfo describes top-level Jenkins controller status.
type ServerInfo struct {
	Version         string `json:"version,omitempty"`
	Mode            string `json:"mode,omitempty"`
	NodeDescription string `json:"nodeDescription,omitempty"`
	Description     string `json:"description,omitempty"`
	NumExecutors    int    `json:"numExecutors"`
	QuietingDown    bool   `json:"quietingDown"`
	UseSecurity     bool   `json:"useSecurity"`
}
