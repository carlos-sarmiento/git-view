package gitservice

import (
	"errors"
	"fmt"
)

// ErrInvalidArgument marks a failure caused by caller-supplied input — a bad
// path, revision, sha, cursor, baseline, or file source — rather than an
// internal Git or filesystem failure. Read handlers map it to 400 Bad Request
// while leaving genuine execution failures as 500 so the two are not conflated.
var ErrInvalidArgument = errors.New("invalid argument")

// invalidArgumentf builds an ErrInvalidArgument error with a descriptive message.
func invalidArgumentf(format string, args ...any) error {
	return fmt.Errorf("%s: %w", fmt.Sprintf(format, args...), ErrInvalidArgument)
}
