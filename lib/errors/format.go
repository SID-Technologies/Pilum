// Copyright 2026 SID Technologies. Licensed under the Apache License 2.0; see LICENSE.

package errors

import (
	"fmt"
	"log/slog"
)

// unpairedKey names an attribute value that arrived without a key.
const unpairedKey = "!BADKEY"

// render splits args between msg's formatting verbs and attributes. It
// returns the finished message and the args left over for attributes.
func render(msg string, args []any) (string, []any) {
	if len(args) == 0 {
		return msg, nil
	}
	needed, exact := countVerbs(msg)
	if exact && needed == 0 {
		return msg, args
	}
	if !exact || needed > len(args) {
		// Explicit argument indexes ("%[2]s") can't be counted, and too
		// few args is the caller's bug that fmt marks as MISSING: either
		// way every arg goes to the format.
		return fmt.Sprintf(msg, args...), nil
	}
	return fmt.Sprintf(msg, args[:needed]...), args[needed:]
}

// countVerbs counts the arguments msg's verbs consume, including "*"
// widths and precisions. exact is false when msg uses explicit argument
// indexes, whose count isn't simply the number of verbs.
func countVerbs(msg string) (int, bool) {
	n := 0
	for i := 0; i < len(msg); i++ {
		if msg[i] != '%' {
			continue
		}
		i++
		if i >= len(msg) {
			break // a trailing "%" consumes nothing
		}
		if msg[i] == '%' {
			continue // "%%" is a literal percent sign
		}
		for i < len(msg) && isFlag(msg[i]) {
			i++
		}
		var used int
		i, used = skipNumber(msg, i)
		n += used
		if i < len(msg) && msg[i] == '.' {
			i, used = skipNumber(msg, i+1)
			n += used
		}
		if i < len(msg) && msg[i] == '[' {
			return n, false
		}
		if i < len(msg) {
			n++ // the verb itself
		}
	}
	return n, true
}

func isFlag(c byte) bool {
	return c == '+' || c == '-' || c == '#' || c == ' ' || c == '0'
}

// skipNumber steps over a width or precision starting at i: digits, or a
// "*" that takes an argument of its own. It returns the index after it and
// the number of arguments it takes (0 or 1).
func skipNumber(msg string, i int) (next, args int) {
	if i < len(msg) && msg[i] == '*' {
		return i + 1, 1
	}
	for i < len(msg) && msg[i] >= '0' && msg[i] <= '9' {
		i++
	}
	return i, 0
}

// toAttrs turns args into slog attributes the way slog.Logger.Log reads
// them: a slog.Attr stands alone, a string key takes the next value, and
// a value without a key is kept under unpairedKey.
func toAttrs(args []any) []slog.Attr {
	if len(args) == 0 {
		return nil
	}
	out := make([]slog.Attr, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch v := args[i].(type) {
		case slog.Attr:
			out = append(out, v)
		case string:
			if i+1 < len(args) {
				out = append(out, slog.Any(v, args[i+1]))
				i++
				continue
			}
			out = append(out, slog.String(unpairedKey, v))
		default:
			out = append(out, slog.Any(unpairedKey, v))
		}
	}
	return out
}
