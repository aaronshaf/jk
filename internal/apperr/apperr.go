// Package apperr defines the error type shared by every jk package and maps
// errors to process exit codes.
package apperr

import (
	"errors"
	"fmt"
)

// Exit codes follow BSD sysexits where applicable. Scripts can rely on them.
const (
	ExitOK          = 0
	ExitFailures    = 1
	ExitConfig      = 2
	ExitAuth        = 3
	ExitNetwork     = 4
	ExitNotFound    = 5
	ExitUsage       = 64
	ExitInternal    = 70
	ExitIO          = 74
	ExitInterrupted = 130
)

// Kind classifies an Error.
type Kind int

const (
	KindInternal Kind = iota
	KindConfig
	KindAuth
	KindNetwork
	KindNotFound
	KindUsage
	KindValidation
)

// Error is the error type returned by jk packages.
type Error struct {
	Kind       Kind
	Message    string
	URL        string
	StatusCode int
	Err        error
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Err }

// New builds an Error.
func New(kind Kind, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

// Wrap builds an Error that wraps cause.
func Wrap(kind Kind, cause error, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...), Err: cause}
}

// ErrFailuresFound signals that `jk failures` found failed nodes. It is not an
// error condition: main exits 1 without printing anything.
var ErrFailuresFound = errors.New("failures found")

// As returns err as an *Error if it is one.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// ExitCode maps an error to a process exit code.
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	if errors.Is(err, ErrFailuresFound) {
		return ExitFailures
	}
	e, ok := As(err)
	if !ok {
		return ExitInternal
	}
	switch e.Kind {
	case KindConfig:
		return ExitConfig
	case KindAuth:
		return ExitAuth
	case KindNetwork, KindValidation:
		// A response jk cannot understand is a server-side problem, not a jk bug.
		return ExitNetwork
	case KindNotFound:
		return ExitNotFound
	case KindUsage:
		return ExitUsage
	default:
		return ExitInternal
	}
}
