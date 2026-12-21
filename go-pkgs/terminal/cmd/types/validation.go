package types

import "regexp"

// RunIDPattern matches a run id: a UTC timestamp with nanoseconds and a short
// random suffix, so sorting ids as strings also sorts them by start time.
var RunIDPattern = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9]{9}-[0-9a-f]{4}$`)

// IsRunID reports whether s is a well-formed run id.
func IsRunID(s string) bool {
	return RunIDPattern.MatchString(s)
}
