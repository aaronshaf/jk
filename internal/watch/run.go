package watch

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/aaronshaf/jk/internal/output"
)

const (
	cursorHome  = "\x1b[H"
	clearToEnd  = "\x1b[J"
	hideCursor  = "\x1b[?25l"
	showCursor  = "\x1b[?25h"
	redrawEvery = time.Second
)

// UI connects Run to a terminal, or to a plain writer when Screen is false.
type UI struct {
	Out   io.Writer
	Style output.Styler
	// Screen redraws the whole view in place; otherwise output is append-only.
	Screen bool
	Quiet  bool
	// Keys delivers keyboard commands. Nil means no keyboard.
	Keys <-chan Key
	// Copy builds the clipboard report for f and returns a status line.
	Copy func(ctx context.Context, f Failure) string
}

type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// Run polls until ctx is done or the user quits. Quitting returns nil;
// cancelling ctx returns ctx's error.
func (w *Watcher) Run(ctx context.Context, ui UI) error {
	parent := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	out := &syncWriter{w: ui.Out}
	st := ui.Style

	pollTick := w.clock.NewTicker(w.opts.Interval)
	defer pollTick.Stop()
	redrawTick := w.clock.NewTicker(redrawEvery)
	defer redrawTick.Stop()

	draw := func() {
		if ui.Quiet || !ui.Screen {
			return
		}
		view := Render(w.Snapshot(), RenderOptions{Style: st, Now: w.clock.Now(), Interval: w.opts.Interval, Screen: true})
		fmt.Fprint(out, hideCursor+cursorHome+view+"\n"+clearToEnd+showCursor)
	}
	say := func(msg string) {
		if !ui.Quiet && !ui.Screen {
			fmt.Fprintln(out, msg)
		}
	}

	stop := func() {
		if ui.Screen {
			fmt.Fprint(out, showCursor)
		}
		fmt.Fprintln(out, st.Gray("\nStopped watching."))
	}

	if !ui.Quiet && !ui.Screen {
		fmt.Fprintln(out, Render(w.Snapshot(), RenderOptions{Style: st, Now: w.clock.Now(), Interval: w.opts.Interval}))
	}
	draw()

	pollDone := make(chan []Failure, 1)
	polling := false
	startPoll := func() {
		if polling {
			return
		}
		polling = true
		go func() {
			f, _ := w.Poll(ctx)
			pollDone <- f
		}()
	}
	copyDone := make(chan struct{}, 1)
	copying := false

	keys := ui.Keys
	for {
		select {
		case <-ctx.Done():
			stop()
			return parent.Err()
		case k, ok := <-keys:
			if !ok {
				keys = nil
				continue
			}
			switch k {
			case KeyQuit:
				stop()
				return nil
			case KeyInterrupt:
				stop()
				return context.Canceled
			case KeyRefresh:
				if !polling {
					w.SetMessage(st.Gray("Refreshing..."))
					startPoll()
					draw()
				}
			case KeyCopy:
				f, ok := w.Selected()
				switch {
				case !ok:
					w.SetMessage(st.Gray("No failures to copy"))
				case ui.Copy != nil && !copying:
					copying = true
					w.SetMessage(st.Gray(fmt.Sprintf("Fetching failure details for #%s...", f.Build.ID)))
					go func() {
						msg := ui.Copy(ctx, f)
						w.SetMessage(msg)
						say(msg)
						copyDone <- struct{}{}
					}()
				}
				draw()
			case KeyUp:
				w.Select(-1)
				draw()
			case KeyDown:
				w.Select(1)
				draw()
			}
		case <-copyDone:
			copying = false
			draw()
		case <-pollTick.C():
			startPoll()
		case <-redrawTick.C():
			draw()
		case f := <-pollDone:
			polling = false
			for _, x := range f {
				say(strings.Join(FormatFailure(x, st, w.clock.Now(), false), "\n"))
			}
			draw()
		}
	}
}
