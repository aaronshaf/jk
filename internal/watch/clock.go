package watch

import "time"

// Ticker is the subset of time.Ticker the watcher needs.
type Ticker interface {
	C() <-chan time.Time
	Stop()
}

// Clock abstracts time so tests never sleep.
type Clock interface {
	Now() time.Time
	NewTicker(d time.Duration) Ticker
}

// RealClock uses the system clock.
type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now() }

func (RealClock) NewTicker(d time.Duration) Ticker { return realTicker{time.NewTicker(d)} }

type realTicker struct{ *time.Ticker }

func (t realTicker) C() <-chan time.Time { return t.Ticker.C }
