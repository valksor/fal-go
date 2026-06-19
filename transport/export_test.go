package transport

import "time"

// SetRetryParamsForTest overrides the package-level retry vars and returns a
// cleanup func that restores them. Call t.Cleanup(SetRetryParamsForTest(...)).
func SetRetryParamsForTest(attempts int, delay time.Duration) func() {
	prevAttempts := maxAttempts
	prevDelay := baseDelay
	maxAttempts = attempts
	baseDelay = delay

	return func() {
		maxAttempts = prevAttempts
		baseDelay = prevDelay
	}
}
