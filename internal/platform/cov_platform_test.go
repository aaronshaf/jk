package platform

import (
	"context"
	"testing"
)

func TestExecCommandAndOSCopyCoverage(t *testing.T) {
	if err := execCommand(context.Background(), "true", nil, "hello"); err != nil {
		t.Fatalf("execCommand(true) failed: %v", err)
	}
	origGoos, origRun := goos, runCommand
	t.Cleanup(func() {
		goos, runCommand = origGoos, origRun
	})
	goos = "darwin"
	runCommand = func(_ context.Context, _ string, _ []string, _ string) error { return nil }
	var sys System
	if !sys.Copy(context.Background(), "hi") {
		t.Fatalf("expected System.Copy to return true")
	}
	sys.Notify(context.Background(), Notification{})
}
