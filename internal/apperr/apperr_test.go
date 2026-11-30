package apperr

import (
	"errors"
	"fmt"
	"testing"
)

func TestExitCode(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"nil", nil, ExitOK},
		{"failures found", ErrFailuresFound, ExitFailures},
		{"wrapped failures found", fmt.Errorf("x: %w", ErrFailuresFound), ExitFailures},
		{"config", New(KindConfig, "c"), ExitConfig},
		{"auth", New(KindAuth, "a"), ExitAuth},
		{"network", New(KindNetwork, "n"), ExitNetwork},
		{"not found", New(KindNotFound, "nf"), ExitNotFound},
		{"usage", New(KindUsage, "u"), ExitUsage},
		{"validation", New(KindValidation, "v"), ExitInternal},
		{"internal", New(KindInternal, "i"), ExitInternal},
		{"plain error", errors.New("boom"), ExitInternal},
		{"wrapped typed", fmt.Errorf("ctx: %w", New(KindAuth, "a")), ExitAuth},
	}
	for _, c := range cases {
		if got := ExitCode(c.err); got != c.want {
			t.Errorf("%s: ExitCode = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestWrapKeepsCause(t *testing.T) {
	cause := errors.New("root")
	e := Wrap(KindNetwork, cause, "failed: %v", cause)
	if !errors.Is(e, cause) || e.Error() != "failed: root" {
		t.Errorf("Wrap = %v (unwrap %v)", e, errors.Unwrap(e))
	}
	if _, ok := As(errors.New("x")); ok {
		t.Error("As should reject foreign errors")
	}
}
