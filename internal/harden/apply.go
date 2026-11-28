package harden

import "errors"

// Apply hardens the process. It is best effort: every step is attempted and
// the failures are returned together, for the caller to report by class.
func Apply() error {
	return errors.Join(disableCoreDumps(), disableDumpable())
}
