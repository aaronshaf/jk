package platform

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type call struct {
	name  string
	args  []string
	stdin string
}

func fake(t *testing.T, os string, fail map[string]bool) *[]call {
	t.Helper()
	var calls []call
	oldOS, oldRun := goos, runCommand
	goos = os
	runCommand = func(_ context.Context, name string, args []string, stdin string) error {
		calls = append(calls, call{name, args, stdin})
		if fail[name] {
			return errors.New("boom")
		}
		return nil
	}
	t.Cleanup(func() { goos, runCommand = oldOS, oldRun })
	return &calls
}

func TestCopyToClipboard(t *testing.T) {
	tests := []struct {
		name  string
		goos  string
		fail  map[string]bool
		want  bool
		calls []call
	}{
		{"darwin", "darwin", nil, true, []call{{"pbcopy", nil, "text"}}},
		{"linux xclip", "linux", nil, true, []call{{"xclip", []string{"-selection", "clipboard"}, "text"}}},
		{"linux falls back to xsel", "linux", map[string]bool{"xclip": true}, true, []call{
			{"xclip", []string{"-selection", "clipboard"}, "text"},
			{"xsel", []string{"--clipboard", "--input"}, "text"},
		}},
		{"linux both missing", "linux", map[string]bool{"xclip": true, "xsel": true}, false, []call{
			{"xclip", []string{"-selection", "clipboard"}, "text"},
			{"xsel", []string{"--clipboard", "--input"}, "text"},
		}},
		{"darwin failure", "darwin", map[string]bool{"pbcopy": true}, false, []call{{"pbcopy", nil, "text"}}},
		{"windows unsupported", "windows", nil, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := fake(t, tt.goos, tt.fail)
			if got := CopyToClipboard(context.Background(), "text"); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			if !reflect.DeepEqual(*calls, tt.calls) && (len(*calls) != 0 || len(tt.calls) != 0) {
				t.Fatalf("calls = %#v, want %#v", *calls, tt.calls)
			}
		})
	}
}

const hostile = `"; rm -rf ~ #`

func TestNotifyDarwinEscapesText(t *testing.T) {
	calls := fake(t, "darwin", nil)
	err := Notify(context.Background(), Notification{Title: hostile, Subtitle: "a\"b", Body: hostile + "\nline\\", Sound: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %#v", *calls)
	}
	c := (*calls)[0]
	if c.name != "osascript" || !reflect.DeepEqual(c.args, []string{"-"}) {
		t.Fatalf("command = %s %v", c.name, c.args)
	}
	want := `display notification "\"; rm -rf ~ #\nline\\" with title "\"; rm -rf ~ #" subtitle "a\"b" sound name "default"`
	if c.stdin != want {
		t.Fatalf("script = %s\nwant     %s", c.stdin, want)
	}
}

func TestNotifyDarwinMinimal(t *testing.T) {
	calls := fake(t, "darwin", nil)
	_ = Notify(context.Background(), Notification{Title: "T", Body: "B"})
	if got := (*calls)[0].stdin; got != `display notification "B" with title "T"` {
		t.Fatalf("script = %s", got)
	}
}

func TestNotifyLinuxPassesArgvOnly(t *testing.T) {
	calls := fake(t, "linux", nil)
	if err := Notify(context.Background(), Notification{Title: hostile, Subtitle: "sub", Body: hostile}); err != nil {
		t.Fatal(err)
	}
	want := []call{{"notify-send", []string{"--urgency=critical", "--app-name=jk", "--", hostile, "sub\n" + hostile}, ""}}
	if !reflect.DeepEqual(*calls, want) {
		t.Fatalf("calls = %#v, want %#v", *calls, want)
	}
}

func TestNotifyUnsupportedPlatformIsNoop(t *testing.T) {
	calls := fake(t, "windows", nil)
	if err := Notify(context.Background(), Notification{Title: "T", Body: "B"}); err != nil || len(*calls) != 0 {
		t.Fatalf("err=%v calls=%v", err, *calls)
	}
}

func TestSystemNotifyIgnoresErrors(t *testing.T) {
	fake(t, "darwin", map[string]bool{"osascript": true})
	System{}.Notify(context.Background(), Notification{Title: "T", Body: "B"})
}
