// Copyright 2026 SID Technologies. Licensed under the Apache License 2.0; see LICENSE.

package errors_test

import (
	stderrors "errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"testing"

	"github.com/sid-technologies/pilum/lib/errors"
)

func TestNewMessage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		msg   string
		attrs []any
		want  string
	}{
		{"plain", "the ledger is locked", nil, "the ledger is locked"},
		{"verbs fill from attrs", "no account %q (%d rows)", []any{"Checking", 3}, `no account "Checking" (3 rows)`},
		{"percent without attrs is literal", "100%s done %d", nil, "100%s done %d"},
		{"literal percent with attrs", "%d%% of %s", []any{40, "budget"}, "40% of budget"},
		{"attrs without verbs stay out of the text", "sync failed", []any{"account", "acc-1"}, "sync failed"},
		{"leftover attrs after verbs", "reading %s", []any{"a.csv", "line", 4}, "reading a.csv"},
		{"star width takes an arg", "[%*d]", []any{4, 7}, "[   7]"},
		{"star precision takes an arg", "%.*f", []any{2, 3.14159}, "3.14"},
		{"flags and width", "%-6s|%04d|%+.1f", []any{"ab", 7, 2.0}, "ab    |0007|+2.0"},
		{"explicit index formats everything", "%[2]s %[1]s", []any{"world", "hello"}, "hello world"},
		{"too few args marks missing", "%s and %s", []any{"one"}, "one and %!s(MISSING)"},
		{"trailing percent", "50%", []any{"k", "v"}, "50%"},
		{"empty message", "", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := errors.New(tc.msg, tc.attrs...).Error()
			if got != tc.want {
				t.Errorf("New(%q, %v) = %q, want %q", tc.msg, tc.attrs, got, tc.want)
			}
		})
	}
}

func TestNewIsDistinct(t *testing.T) {
	t.Parallel()
	a := errors.New("same text")
	b := errors.New("same text")
	if errors.Is(a, b) {
		t.Error("two errors from New with the same text match each other")
	}
	if !errors.Is(a, a) {
		t.Error("an error from New does not match itself")
	}
	if errors.Unwrap(a) != nil {
		t.Error("an error from New wraps something")
	}
}

func TestWrapMessage(t *testing.T) {
	t.Parallel()
	base := errors.New("permission denied")
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"plain", errors.Wrap(base, "opening the ledger"), "opening the ledger: permission denied"},
		{"verbs", errors.Wrap(base, "opening %s", "/data/x.duckdb"), "opening /data/x.duckdb: permission denied"},
		{"attrs only", errors.Wrap(base, "opening the ledger", "path", "/data"), "opening the ledger: permission denied"},
		{"percent without attrs", errors.Wrap(base, "at 100%s"), "at 100%s: permission denied"},
		{"empty message keeps the cause's text", errors.Wrap(base, ""), "permission denied"},
		{"nested", errors.Wrap(errors.Wrap(base, "inner"), "outer %d", 2), "outer 2: inner: permission denied"},
		{"standard library cause", errors.Wrap(fs.ErrNotExist, "reading rules"), "reading rules: file does not exist"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.err.Error(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWrapNilPanics(t *testing.T) {
	t.Parallel()
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("Wrap(nil, ...) did not panic")
		}
		s, ok := r.(string)
		if !ok || s == "" {
			t.Fatalf("panic value %#v is not a readable message", r)
		}
	}()
	_ = errors.Wrap(nil, "this is a bug")
}

func TestAttrsThroughWrapping(t *testing.T) {
	t.Parallel()
	base := errors.New("bad row %d", 7, "file", "a.csv", slog.Int("line", 9))
	mid := errors.Wrap(base, "importing", "account", "acc-1")
	top := errors.WithKind(errors.Wrap(mid, "sync %s", "now"), errors.KindInvalid)

	got := attrStrings(errors.Attrs(top))
	want := []string{"account=acc-1", "file=a.csv", "line=9"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("Attrs = %v, want %v", got, want)
	}
	if top.Error() != "sync now: importing: bad row 7" {
		t.Errorf("text = %q", top.Error())
	}
}

func TestAttrsShapes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		attrs []any
		want  []string
	}{
		{"pairs", []any{"a", 1, "b", "two"}, []string{"a=1", "b=two"}},
		{"slog attr", []any{slog.Bool("ok", true)}, []string{"ok=true"}},
		{"dangling key", []any{"a", 1, "lonely"}, []string{"a=1", "!BADKEY=lonely"}},
		{"value without key", []any{42}, []string{"!BADKEY=42"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := attrStrings(errors.Attrs(errors.New("x", tc.attrs...)))
			if fmt.Sprint(got) != fmt.Sprint(tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
	if errors.Attrs(nil) != nil {
		t.Error("Attrs(nil) is not empty")
	}
	if errors.Attrs(fs.ErrNotExist) != nil {
		t.Error("a standard library error has attributes")
	}
	if errors.Attrs(errors.New("%s", "formatted")) != nil {
		t.Error("format args were kept as attributes")
	}
}

func TestAttrsThroughJoin(t *testing.T) {
	t.Parallel()
	joined := stderrors.Join(errors.New("a", "k1", 1), errors.New("b", "k2", 2))
	got := attrStrings(errors.Attrs(errors.Wrap(joined, "both")))
	want := []string{"k1=1", "k2=2"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

var errSentinel = errors.New("sentinel")

type codeError struct{ code int }

func (c *codeError) Error() string { return fmt.Sprintf("code %d", c.code) }

func TestIsAcrossWrapChain(t *testing.T) {
	t.Parallel()
	chain := errors.Wrap(errors.WithKind(errors.Wrap(errSentinel, "inner"), errors.KindConflict), "outer")
	if !errors.Is(chain, errSentinel) {
		t.Error("Is does not find a sentinel under Wrap and WithKind")
	}
	if !stderrors.Is(chain, errSentinel) {
		t.Error("the standard library's Is does not see through the chain")
	}
	if errors.Is(chain, errors.New("sentinel")) {
		t.Error("Is matched a different error with the same text")
	}
	if !errors.Is(errors.Wrap(os.ErrNotExist, "stat"), fs.ErrNotExist) {
		t.Error("Is does not find a standard library sentinel")
	}
	if errors.Is(nil, errSentinel) {
		t.Error("Is(nil, x) is true")
	}
	if !errors.Is(nil, nil) {
		t.Error("Is(nil, nil) is false")
	}
	if !errors.Is(fmt.Errorf("std: %w", chain), errSentinel) {
		t.Error("Is does not see through fmt.Errorf around our chain")
	}
}

func TestAsAcrossWrapChain(t *testing.T) {
	t.Parallel()
	chain := errors.Wrap(errors.WithKind(errors.Wrap(&codeError{code: 7}, "inner"), errors.KindInvalid), "outer %s", "x")
	var ce *codeError
	if !errors.As(chain, &ce) || ce.code != 7 {
		t.Fatalf("As did not find *codeError: %v", ce)
	}
	var pe *fs.PathError
	if errors.As(chain, &pe) {
		t.Error("As found a type that is not in the chain")
	}
	if errors.As(nil, &ce) {
		t.Error("As(nil) is true")
	}
	_, statErr := os.Stat("/definitely/not/here")
	if !errors.As(errors.Wrap(statErr, "checking"), &pe) {
		t.Error("As does not find *fs.PathError through Wrap")
	}
}

func TestUnwrap(t *testing.T) {
	t.Parallel()
	base := errors.New("base")
	wrapped := errors.Wrap(base, "ctx")
	if errors.Unwrap(wrapped) != base {
		t.Error("Unwrap(Wrap(base)) is not base")
	}
	if errors.Unwrap(base) != nil {
		t.Error("Unwrap(New) is not nil")
	}
	if errors.Unwrap(nil) != nil {
		t.Error("Unwrap(nil) is not nil")
	}
	kinded := errors.WithKind(base, errors.KindNotFound)
	if errors.Unwrap(kinded) != base {
		t.Error("Unwrap(WithKind(base)) is not base")
	}
}

func TestKinds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		kind Kind
		text string
	}{
		{"invalid", errors.Invalid("bad date %q", "13/45"), errors.KindInvalid, `bad date "13/45"`},
		{"not found", errors.NotFound("no rule %d", 4), errors.KindNotFound, "no rule 4"},
		{"conflict", errors.Conflict("already linked"), errors.KindConflict, "already linked"},
		{"unavailable", errors.Unavailable("quota used", "left", 0), errors.KindUnavailable, "quota used"},
		{"plain New", errors.New("boom"), errors.KindUnknown, "boom"},
		{"standard error", fs.ErrPermission, errors.KindUnknown, "permission denied"},
		{"wrapped keeps kind", errors.Wrap(errors.NotFound("no goal"), "loading"), errors.KindNotFound, "loading: no goal"},
		{"outermost kind wins", errors.WithKind(errors.Invalid("x"), errors.KindConflict), errors.KindConflict, "x"},
		{"through fmt.Errorf", fmt.Errorf("std: %w", errors.Unavailable("later")), errors.KindUnavailable, "std: later"},
		{"through Join", stderrors.Join(errors.New("a"), errors.Conflict("b")), errors.KindConflict, "a\nb"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := errors.KindOf(tc.err); got != tc.kind {
				t.Errorf("KindOf = %d, want %d", got, tc.kind)
			}
			if tc.err.Error() != tc.text {
				t.Errorf("text = %q, want %q", tc.err.Error(), tc.text)
			}
		})
	}
	if errors.KindOf(nil) != errors.KindUnknown {
		t.Error("KindOf(nil) is not KindUnknown")
	}
	if errors.WithKind(nil, errors.KindInvalid) != nil {
		t.Error("WithKind(nil) is not nil")
	}
}

func TestKindKeepsSentinelIdentity(t *testing.T) {
	t.Parallel()
	notFound := errors.NotFound("no such thing")
	if !errors.Is(errors.Wrap(notFound, "looking"), notFound) {
		t.Error("a Kind sentinel is not found through Wrap")
	}
	if errors.Is(errors.NotFound("no such thing"), notFound) {
		t.Error("two Kind errors with the same text match")
	}
}

// Kind is a local alias so the table above reads cleanly.
type Kind = errors.Kind

func attrStrings(attrs []slog.Attr) []string {
	out := make([]string, 0, len(attrs))
	for _, a := range attrs {
		out = append(out, a.String())
	}
	return out
}
