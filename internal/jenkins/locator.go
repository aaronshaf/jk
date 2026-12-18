package jenkins

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/aaronshaf/jk/internal/apperr"
)

// PipelineInfo identifies one build. Path is decoded, e.g.
// "pipelines/Team Apps/sample_job".
type PipelineInfo struct {
	Path        string
	BuildNumber int
}

// JobInfo identifies a job without a build number.
type JobInfo struct {
	Path string
}

var (
	jobURLRegex               = regexp.MustCompile(`/job/([^/]+(?:/job/[^/]+)*)/(\d+)`)
	pipelineURLRegex          = regexp.MustCompile(`/pipelines/([^/]+(?:/[^/]+)*)/runs/(\d+)`)
	pipelinePathRegex         = regexp.MustCompile(`^pipelines/([^/]+(?:/[^/]+)*)/(\d+)$`)
	pipelinePathWithRunsRegex = regexp.MustCompile(`^pipelines/([^/]+(?:/[^/]+)*)/runs/(\d+)$`)
	pipelineNodeURLRegex      = regexp.MustCompile(`/pipelines/([^/]+(?:/[^/]+)*)/detail/[^/]+/(\d+)/pipeline/(\d+)`)
	jobURLNoBuildRegex        = regexp.MustCompile(`/job/([^/]+(?:/job/[^/]+)*)/?$`)
	jobPipelineURLRegex       = regexp.MustCompile(`/pipelines/([^/]+(?:/[^/]+)*)/?$`)
	jobPathRegex              = regexp.MustCompile(`^pipelines/([^/]+(?:/[^/]+)*)/?$`)
	// Blue Ocean browser URLs name the folder path in one segment with %2F
	// separators: /blue/organizations/jenkins/Folder%2Fjob/detail/job/12/pipeline/34
	blueBuildURLRegex       = regexp.MustCompile(`/blue/organizations/jenkins/([^/]+)/detail/([^/]+)/(\d+)(?:/|$)`)
	blueNodeURLRegex        = regexp.MustCompile(`/blue/organizations/jenkins/([^/]+)/detail/([^/]+)/(\d+)/pipeline/(\d+)`)
	blueJobURLRegex         = regexp.MustCompile(`/blue/organizations/jenkins/([^/]+)(?:/(?:activity|branches|pr|trends))?/?$`)
	encodedSlashRegex       = regexp.MustCompile(`(?i)%2f`)
	jobSeparatorRegex       = regexp.MustCompile(`/job/`)
	pipelinesSeparatorRegex = regexp.MustCompile(`/pipelines/`)
	invalidPathMessage      = "Pipeline path contains invalid characters. Path separators, shell metacharacters, control characters and '.'/'..' segments are not allowed."
	unsafeSegmentChars      = "\\/?#;&|$`<>\"'"
)

type pathExtractor func(m []string) string

// Convert "Foo/job/Bar" to "Foo/Bar".
func fromJobURL(m []string) string { return jobSeparatorRegex.ReplaceAllString(m[1], "/") }

// Drop the /pipelines/ prefixes of the Blue Ocean path: "A/pipelines/B" -> "A/B".
func fromPipelineURL(m []string) string { return pipelinesSeparatorRegex.ReplaceAllString(m[1], "/") }
func fromPlainPath(m []string) string   { return m[1] }

type format struct {
	re      *regexp.Regexp
	extract pathExtractor
}

var buildFormats = []format{
	{jobURLRegex, fromJobURL},
	{pipelineURLRegex, fromPipelineURL},
	{pipelinePathWithRunsRegex, fromPlainPath},
	{pipelinePathRegex, fromPlainPath},
}

var jobFormats = []format{
	{jobURLNoBuildRegex, fromJobURL},
	{jobPipelineURLRegex, fromPipelineURL},
	{jobPathRegex, fromPlainPath},
}

// decodeSegment mirrors JavaScript's decodeURIComponent: bad escapes and
// invalid UTF-8 are rejected.
func decodeSegment(s string) (string, bool) {
	v, err := url.PathUnescape(s)
	if err != nil || !utf8.ValidString(v) {
		return "", false
	}
	return v, true
}

// normalizePipelinePath decodes every segment and rejects unsafe ones. It
// returns false for path traversal, separators, control characters and shell
// metacharacters.
func normalizePipelinePath(path string) (string, bool) {
	var decoded []string
	for _, seg := range strings.Split(path, "/") {
		if seg == "" {
			continue
		}
		v, ok := decodeSegment(seg)
		if !ok || strings.TrimSpace(v) == "" || v == "." || v == ".." {
			return "", false
		}
		if strings.ContainsAny(v, unsafeSegmentChars) {
			return "", false
		}
		for _, r := range v {
			if r < 0x20 || r == 0x7f {
				return "", false
			}
		}
		decoded = append(decoded, v)
	}
	if len(decoded) == 0 {
		return "", false
	}
	return strings.Join(decoded, "/"), true
}

// blueOceanPath turns the folder segment and branch segment of a Blue Ocean URL
// into a raw path. The folder segment separates folders with %2F. The branch
// segment repeats the job name for a plain pipeline; for a multibranch job it
// is the branch, which becomes one more path segment with its own slashes
// encoded, the same shape Jenkins uses in /job/ URLs.
func blueOceanPath(name, branch string) (string, bool) {
	raw := encodedSlashRegex.ReplaceAllString(name, "/")
	segs := strings.Split(raw, "/")
	last, ok := decodeSegment(segs[len(segs)-1])
	if !ok {
		return "", false
	}
	b, ok := decodeSegment(branch)
	if !ok {
		return "", false
	}
	if b != last && branch != "" {
		// Encoded twice because the raw path is decoded once more by toSafePath.
		raw += "/" + EncodeURIComponent(EncodeURIComponent(b))
	}
	return raw, true
}

func toSafePath(raw, locator string) (string, error) {
	p, ok := normalizePipelinePath("pipelines/" + raw)
	if !ok || p == "pipelines" {
		return "", apperr.New(apperr.KindUsage, "%s (locator: %s)", invalidPathMessage, locator)
	}
	return p, nil
}

// ParseLocator parses a build locator (URL or pipeline path) into PipelineInfo.
func ParseLocator(locator string) (PipelineInfo, error) {
	for _, f := range buildFormats {
		m := f.re.FindStringSubmatch(locator)
		if m == nil {
			continue
		}
		n, err := strconv.Atoi(m[2])
		if err != nil {
			return PipelineInfo{}, apperr.New(apperr.KindUsage, "Invalid build number in locator: %s", locator)
		}
		p, err := toSafePath(f.extract(m), locator)
		if err != nil {
			return PipelineInfo{}, err
		}
		return PipelineInfo{Path: p, BuildNumber: n}, nil
	}
	if m := blueBuildURLRegex.FindStringSubmatch(locator); m != nil {
		raw, ok := blueOceanPath(m[1], m[2])
		n, err := strconv.Atoi(m[3])
		if !ok || err != nil {
			return PipelineInfo{}, apperr.New(apperr.KindUsage, "%s (locator: %s)", invalidPathMessage, locator)
		}
		p, perr := toSafePath(raw, locator)
		if perr != nil {
			return PipelineInfo{}, perr
		}
		return PipelineInfo{Path: p, BuildNumber: n}, nil
	}
	return PipelineInfo{}, apperr.New(apperr.KindUsage, `Invalid locator format. Expected one of:
  - Jenkins URL: https://jenkins.example.com/job/MyProject/123/
  - Pipeline URL: https://jenkins.example.com/.../pipelines/MyProject/runs/123
  - Pipeline path: pipelines/MyProject/123
  - Pipeline path with runs: pipelines/MyProject/runs/123
  - Blue Ocean URL: https://jenkins.example.com/blue/organizations/jenkins/Folder%%2FJob/detail/Job/123/pipeline`)
}

// ParseJobLocator parses a job locator (no build number).
func ParseJobLocator(locator string) (JobInfo, error) {
	for _, f := range jobFormats {
		m := f.re.FindStringSubmatch(locator)
		if m == nil {
			continue
		}
		p, err := toSafePath(f.extract(m), locator)
		if err != nil {
			return JobInfo{}, err
		}
		return JobInfo{Path: p}, nil
	}
	if m := blueJobURLRegex.FindStringSubmatch(locator); m != nil {
		raw := encodedSlashRegex.ReplaceAllString(m[1], "/")
		p, err := toSafePath(raw, locator)
		if err != nil {
			return JobInfo{}, err
		}
		return JobInfo{Path: p}, nil
	}
	return JobInfo{}, apperr.New(apperr.KindUsage, `Invalid job locator format. Expected one of:
  - Jenkins job URL: https://jenkins.example.com/job/MyProject/
  - Pipeline URL: https://jenkins.example.com/.../pipelines/MyProject/
  - Pipeline path: pipelines/MyProject
  - Blue Ocean URL: https://jenkins.example.com/blue/organizations/jenkins/Folder%%2FJob/activity`)
}

// ParseNodeURL parses a Blue Ocean node URL into build info and node id.
func ParseNodeURL(u string) (PipelineInfo, string, error) {
	m := pipelineNodeURLRegex.FindStringSubmatch(u)
	if m == nil {
		if bm := blueNodeURLRegex.FindStringSubmatch(u); bm != nil {
			raw, ok := blueOceanPath(bm[1], bm[2])
			n, err := strconv.Atoi(bm[3])
			if ok && err == nil {
				if p, perr := toSafePath(raw, u); perr == nil {
					return PipelineInfo{Path: p, BuildNumber: n}, bm[4], nil
				} else {
					return PipelineInfo{}, "", perr
				}
			}
			return PipelineInfo{}, "", apperr.New(apperr.KindUsage, "%s (locator: %s)", invalidPathMessage, u)
		}
		return PipelineInfo{}, "", apperr.New(apperr.KindUsage, `Invalid node URL format. Expected a Blue Ocean pipeline node URL like:
  https://jenkins.example.com/blue/organizations/jenkins/Folder%%2FJob/detail/Job/123/pipeline/45
  https://jenkins.example.com/blue/.../pipelines/Project/Branch/detail/Branch/BuildNumber/pipeline/NodeId`)
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return PipelineInfo{}, "", apperr.New(apperr.KindUsage, "Invalid build number in node URL: %s", u)
	}
	p, err := toSafePath(fromPipelineURL(m), u)
	if err != nil {
		return PipelineInfo{}, "", err
	}
	return PipelineInfo{Path: p, BuildNumber: n}, m[3], nil
}

const uriUnreserved = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.!~*'()"

// EncodeURIComponent matches JavaScript's encodeURIComponent.
func EncodeURIComponent(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if strings.IndexByte(uriUnreserved, c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// encodeSegment encodes one path segment taken from server data. Dot segments
// are percent-encoded so they cannot climb out of the intended path.
func encodeSegment(s string) string {
	if s == "." || s == ".." {
		return strings.ReplaceAll(s, ".", "%2E")
	}
	return EncodeURIComponent(s)
}

func encodePath(path string) string {
	segs := strings.Split(path, "/")
	for i, s := range segs {
		segs[i] = EncodeURIComponent(s)
	}
	return strings.Join(segs, "/")
}

func classicPath(info PipelineInfo) string {
	rel := strings.TrimPrefix(info.Path, "pipelines/")
	segs := strings.Split(rel, "/")
	for i, s := range segs {
		segs[i] = "job/" + EncodeURIComponent(s)
	}
	return strings.Join(segs, "/")
}

const blueRest = "/blue/rest/organizations/jenkins/"

// ReplayPath is the Blue Ocean path that replays a whole build.
func ReplayPath(info PipelineInfo) string {
	return fmt.Sprintf("%s%s/runs/%d/replay/", blueRest, encodePath(info.Path), info.BuildNumber)
}

// ClassicRestartStagePath restarts a Declarative Pipeline from a stage.
func ClassicRestartStagePath(info PipelineInfo, stage string) string {
	return fmt.Sprintf("/%s/%d/restart/restartPipeline?stageName=%s", classicPath(info), info.BuildNumber, EncodeURIComponent(stage))
}

// ClassicStopPath stops a build.
func ClassicStopPath(info PipelineInfo) string {
	return fmt.Sprintf("/%s/%d/stop", classicPath(info), info.BuildNumber)
}

// RunsAPIPath lists runs for a job.
func RunsAPIPath(job JobInfo, limit int) string {
	return RunsPageAPIPath(job, 0, limit)
}

// RunsPageAPIPath lists runs of a job starting at start (newest first).
func RunsPageAPIPath(job JobInfo, start, limit int) string {
	if start == 0 {
		return fmt.Sprintf("%s%s/runs/?limit=%d", blueRest, encodePath(job.Path), limit)
	}
	return fmt.Sprintf("%s%s/runs/?start=%d&limit=%d", blueRest, encodePath(job.Path), start, limit)
}

// NodesAPIPath lists nodes of a build.
func NodesAPIPath(info PipelineInfo) string {
	return fmt.Sprintf("%s%s/runs/%d/nodes/", blueRest, encodePath(info.Path), info.BuildNumber)
}

// NodeConsoleAPIPath returns a node's console log.
func NodeConsoleAPIPath(info PipelineInfo, nodeID string) string {
	return fmt.Sprintf("%s%s/runs/%d/nodes/%s/log/", blueRest, encodePath(info.Path), info.BuildNumber, encodeSegment(nodeID))
}

// BuildWebURL is the human-facing Blue Ocean URL of a build.
func BuildWebURL(base string, info PipelineInfo) string {
	base = strings.TrimSuffix(base, "/")
	segs := strings.Split(info.Path, "/")
	last := segs[len(segs)-1]
	return fmt.Sprintf("%s/blue/organizations/jenkins/%s/detail/%s/%d/", base, encodePath(info.Path), EncodeURIComponent(last), info.BuildNumber)
}

// NodeWebURL is the human-facing URL of one node.
func NodeWebURL(base string, info PipelineInfo, nodeID string) string {
	return BuildWebURL(base, info) + "pipeline/" + encodeSegment(nodeID)
}
