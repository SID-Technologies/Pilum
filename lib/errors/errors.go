// Copyright 2026 SID Technologies. Licensed under the Apache License 2.0; see LICENSE.

// Package errors is Magpie's error package: errors that carry a message,
// an optional cause and slog attributes, plus a Kind that decides the HTTP
// status an error leaves the API with. It also stands in for the standard
// library's errors package (Is, As, Unwrap), so one import serves both.
//
// Nothing here prints. An error is shown once, by whoever finally handles
// it (cmd.Execute for a command, writeError for a request), so an error a
// caller handles or ignores never reaches the user.
package errors

import (
	stderrors "errors"
	"log/slog"
)

// failure is the error New and Wrap return: a message, the error it wraps
// (nil for New) and the attributes given alongside the message.
type failure struct {
	msg   string
	cause error
	attrs []slog.Attr
}

// Error is the message, then the cause's text after a colon.
func (f *failure) Error() string {
	if f.cause == nil {
		return f.msg
	}
	if f.msg == "" {
		return f.cause.Error()
	}
	return f.msg + ": " + f.cause.Error()
}

// Unwrap returns the wrapped error, or nil for an error made by New.
func (f *failure) Unwrap() error {
	return f.cause
}

// New returns an error with the given message. When msg contains
// formatting verbs, the leading attrs fill them as in fmt.Sprintf
// (New("no account %q", name)); whatever is left over, or every attr when
// msg has no verbs, is kept as slog attributes: key/value pairs or
// slog.Attr values. A message without attrs is used as written, so a "%"
// in it is safe.
//
// It prints nothing: an error is printed once, by whoever finally handles
// it (cmd.Execute for a command's error).
func New(msg string, attrs ...any) error {
	text, rest := render(msg, attrs)
	return &failure{msg: text, attrs: toAttrs(rest)}
}

// Wrap returns an error that adds context to err: its text is msg, a
// colon, then err's text, and Is, As and KindOf see through it to err.
// msg and attrs behave as in New: a format string when msg has verbs
// ("describing %s", name), attributes otherwise.
//
// Wrap panics when err is nil. Wrapping nothing is a bug at the call site
// (usually a missing "if err != nil"), and an error built around nothing
// would turn success into a failure.
func Wrap(err error, msg string, attrs ...any) error {
	if err == nil {
		panic("errors.Wrap called with a nil error (message: " + msg + ")")
	}
	text, rest := render(msg, attrs)
	return &failure{msg: text, cause: err, attrs: toAttrs(rest)}
}

// Attrs returns the slog attributes recorded on err and every error it
// wraps, outermost first.
func Attrs(err error) []slog.Attr {
	var out []slog.Attr
	walk(err, func(e error) {
		f, ok := e.(*failure)
		if ok {
			out = append(out, f.attrs...)
		}
	})
	return out
}

// walk calls visit for err and each error beneath it, depth first,
// following both Unwrap() error and Unwrap() []error.
func walk(err error, visit func(error)) {
	if err == nil {
		return
	}
	visit(err)
	switch u := err.(type) {
	case interface{ Unwrap() error }:
		walk(u.Unwrap(), visit)
	case interface{ Unwrap() []error }:
		for _, e := range u.Unwrap() {
			walk(e, visit)
		}
	default:
		// err wraps nothing: the walk ends here.
	}
}

// Is reports whether err, or any error it wraps, matches target: equal to
// it, or with an Is(error) bool method that says so. It is the standard
// library's errors.Is.
func Is(err, target error) bool {
	return stderrors.Is(err, target)
}

// As finds the first error in err's chain that target can hold, sets
// target to it and returns true. target must be a non-nil pointer to an
// interface or to a type implementing error, or As panics. It is the
// standard library's errors.As.
func As(err error, target any) bool {
	return stderrors.As(err, target)
}

// Unwrap returns the error err wraps, or nil if it wraps none (or wraps
// several, through Unwrap() []error). It is the standard library's
// errors.Unwrap.
func Unwrap(err error) error {
	return stderrors.Unwrap(err)
}
