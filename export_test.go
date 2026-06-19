package fal

// SetDefaultClientForTest replaces the package-level defaultClient singleton
// with c and returns a restore function. The default sync.OnceValue is
// reassignable because defaultClient is a plain var holding the OnceValue
// func; swapping the var replaces what Default() calls.
//
// Callers MUST NOT use t.Parallel() — they share the package-level var.
func SetDefaultClientForTest(c *Client) func() {
	prev := defaultClient
	defaultClient = func() *Client { return c }

	return func() { defaultClient = prev }
}
