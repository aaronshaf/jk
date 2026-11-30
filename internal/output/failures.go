package output

import (
	"fmt"
	"strings"

	"github.com/aaronshaf/jk/internal/jenkins"
)

// BuildGroup is a set of failures from one build. Pipeline is the last path
// segment, matching the legacy output.
type BuildGroup struct {
	Pipeline    string
	BuildNumber string
	Failures    []jenkins.FailureReport
}

// GroupByBuild groups failures by build in first-seen order.
func GroupByBuild(failures []jenkins.FailureReport) []BuildGroup {
	var groups []BuildGroup
	index := map[string]int{}
	for _, f := range failures {
		key := fmt.Sprintf("%s/%d", f.Pipeline, f.BuildNumber)
		i, ok := index[key]
		if !ok {
			parts := strings.Split(key, "/")
			pipeline, number := parts[len(parts)-2], parts[len(parts)-1]
			groups = append(groups, BuildGroup{Pipeline: pipeline, BuildNumber: number})
			i = len(groups) - 1
			index[key] = i
		}
		groups[i].Failures = append(groups[i].Failures, f)
	}
	return groups
}

// FailuresText renders failures for a terminal.
func FailuresText(s Styler, failures []jenkins.FailureReport, includeFull bool) string {
	if len(failures) == 0 {
		return s.Bold("No failures found!") + " \U0001F389"
	}
	var l []string
	for _, g := range GroupByBuild(failures) {
		l = append(l, "", s.Yellow(fmt.Sprintf("For build %s/%s:", g.Pipeline, g.BuildNumber)), "")
		for _, f := range g.Failures {
			l = append(l, failureText(s, f, includeFull), "")
		}
	}
	return strings.Join(l, "\n")
}

func failureText(s Styler, f jenkins.FailureReport, includeFull bool) string {
	l := []string{
		fmt.Sprintf("  %s %s %s", s.Red(IconFailure), s.Bold(CleanLine(f.DisplayName)), s.Red("(FAILURE)")),
		"     " + s.Gray(CleanLine(f.URL)),
	}
	if includeFull && f.ConsoleOutput != nil && *f.ConsoleOutput != "" {
		l = append(l, "", s.Gray("     --- Console Output ---"))
		for _, line := range strings.Split(CleanText(*f.ConsoleOutput), "\n") {
			l = append(l, s.Gray("     "+line))
		}
		l = append(l, s.Gray("     --- End Output ---"))
	}
	return strings.Join(l, "\n")
}
