// Copyright 2026 SID Technologies. Licensed under the Apache License 2.0; see LICENSE.

package errors

// Kind classifies an error for the API boundary: which HTTP status it
// leaves as, decided where the error is created (adapted from Statio's
// pkg/errors).
type Kind int

const (
	// KindUnknown is an unclassified error: a server fault (500).
	KindUnknown Kind = iota
	// KindInvalid is a well-formed request that is wrong (400).
	KindInvalid
	// KindNotFound is a thing that does not exist (404).
	KindNotFound
	// KindConflict is a thing that already exists, or a state that forbids the operation (409).
	KindConflict
	// KindUnavailable is a dependency or limit that refuses for now (503).
	KindUnavailable
)

// classified attaches a Kind to an error without changing its text.
type classified struct {
	err  error
	kind Kind
}

func (c *classified) Error() string {
	return c.err.Error()
}

func (c *classified) Unwrap() error {
	return c.err
}

// WithKind classifies an existing error. A nil error stays nil.
func WithKind(err error, kind Kind) error {
	if err == nil {
		return nil
	}
	return &classified{err: err, kind: kind}
}

// Invalid creates a KindInvalid error. msg and attrs work as in New.
func Invalid(msg string, attrs ...any) error {
	return WithKind(New(msg, attrs...), KindInvalid)
}

// NotFound creates a KindNotFound error. msg and attrs work as in New.
func NotFound(msg string, attrs ...any) error {
	return WithKind(New(msg, attrs...), KindNotFound)
}

// Conflict creates a KindConflict error. msg and attrs work as in New.
func Conflict(msg string, attrs ...any) error {
	return WithKind(New(msg, attrs...), KindConflict)
}

// Unavailable creates a KindUnavailable error. msg and attrs work as in New.
func Unavailable(msg string, attrs ...any) error {
	return WithKind(New(msg, attrs...), KindUnavailable)
}

// KindOf reports an error's classification, walking the wrap chain: the
// outermost Kind wins, and an error with none is KindUnknown.
func KindOf(err error) Kind {
	var c *classified
	if As(err, &c) {
		return c.kind
	}
	return KindUnknown
}
