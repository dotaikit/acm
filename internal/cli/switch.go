package cli

import (
	"fmt"
	"io"

	"acm/internal/core"
)

func printSwitchError(stderr io.Writer, err error) int {
	var failure *core.SwitchFailure
	if ok := errorAsSwitch(err, &failure); ok {
		fmt.Fprintln(stderr, failure.Text)
		return failure.Code
	}
	fmt.Fprintf(stderr, "acm: %v\n", err)
	return 1
}

func errorAsSwitch(err error, target **core.SwitchFailure) bool {
	failure, ok := err.(*core.SwitchFailure)
	if !ok || failure == nil {
		return false
	}
	*target = failure
	return true
}
