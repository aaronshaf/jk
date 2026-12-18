package watch

import (
	"testing"
	"time"
)

func TestRealClockCoverage(t *testing.T) {
	c := RealClock{}
	if c.Now().IsZero() {
		t.Fatalf("expected non-zero Now()")
	}
	tk := c.NewTicker(5 * time.Millisecond)
	defer tk.Stop()
	select {
	case <-tk.C():
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for realTicker tick")
	}
}
