package cli

import (
	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/jenkins"
	"github.com/spf13/cobra"
)

// pageFlags holds --limit/--offset for list commands. A limit of 0 means no limit.
type pageFlags struct {
	limit, offset int
}

func addPageFlags(cmd *cobra.Command, p *pageFlags, what string) {
	cmd.Flags().IntVar(&p.limit, "limit", 0, "Show at most this many "+what+" (0 = all)")
	cmd.Flags().IntVar(&p.offset, "offset", 0, "Skip this many "+what+" before listing")
	cmd.PreRunE = func(*cobra.Command, []string) error { return p.validate() }
}

func (p pageFlags) validate() error {
	if p.limit < 0 || p.offset < 0 {
		return apperr.New(apperr.KindUsage, "--limit and --offset must not be negative")
	}
	return nil
}

// paginate returns the requested window of items and, when more remain, tells
// the user on stderr which --offset fetches the next page.
func paginate[T any](env *Env, items []T, p pageFlags) []T {
	total := len(items)
	if p.offset >= total {
		return []T{}
	}
	end := total
	if p.limit > 0 && p.offset+p.limit < total {
		end = p.offset + p.limit
		env.warn("More results: showing %d-%d of %d. Next page: --offset %d\n", p.offset+1, end, total, end)
	}
	return items[p.offset:end]
}

// paginateSuites windows test cases across all suites, keeping suite grouping.
func paginateSuites(env *Env, suites []jenkins.TestSuite, p pageFlags) []jenkins.TestSuite {
	type ref struct{ suite, idx int }
	var refs []ref
	for si, s := range suites {
		for ci := range s.Cases {
			refs = append(refs, ref{si, ci})
		}
	}
	window := paginate(env, refs, p)
	out := []jenkins.TestSuite{}
	for _, r := range window {
		if n := len(out); n == 0 || out[n-1].Name != suites[r.suite].Name {
			out = append(out, jenkins.TestSuite{Name: suites[r.suite].Name, Duration: suites[r.suite].Duration})
		}
		out[len(out)-1].Cases = append(out[len(out)-1].Cases, suites[r.suite].Cases[r.idx])
	}
	return out
}
