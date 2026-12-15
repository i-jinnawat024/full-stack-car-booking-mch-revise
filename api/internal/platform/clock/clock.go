// Package clock provides the production time source. Domain packages declare
// their own one-method Clock interface; tests pass a fixed clock instead.
package clock

import "time"

// System returns the real wall-clock time.
type System struct{}

func (System) Now() time.Time { return time.Now() }
