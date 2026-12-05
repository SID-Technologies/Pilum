package rollback

import (
	stderrors "errors"
	"fmt"
)

// ErrNothingToDo marks a plan that found nothing to roll back: there is no
// earlier version, or the instance already runs the target. It is not a
// failure. In a multi-region rollback one region may have nothing to undo
// while another does, and that region is reported as skipped. Test for it
// with errors.Is; wrapping (lib/errors.Wrap) keeps it matchable.
var ErrNothingToDo = stderrors.New("nothing to roll back")

// nothingToDoError carries the reason while matching ErrNothingToDo.
type nothingToDoError struct{ msg string }

func (e nothingToDoError) Error() string { return e.msg }

// Is makes errors.Is(err, ErrNothingToDo) true.
func (nothingToDoError) Is(target error) bool { return target == ErrNothingToDo }

// nothingToDo builds an ErrNothingToDo error with a reason. Unlike
// lib/errors.New it prints nothing: being skipped is not an error, and the
// caller reports it as a skip.
func nothingToDo(format string, args ...any) error {
	return nothingToDoError{msg: fmt.Sprintf(format, args...)}
}
