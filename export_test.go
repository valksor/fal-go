package fal

// SetBasesForTest points every transport base URL at u. It is the test seam that
// replaces direct mutation of the (now sub-package) base-URL fields, used by tests
// that drive the client against an httptest server.
//
// It deliberately does not override the auth manager's auth host: the test client
// always uses a static key (WithKey), so credential resolution never reaches the
// auth endpoint. Tests that exercise the token-refresh path construct an
// auth.Manager directly (see package auth) rather than going through the facade.
func (c *Client) SetBasesForTest(u string) {
	c.core.RunBase = u
	c.core.QueueBase = u
	c.core.RestBase = u
	c.core.CDNBase = u
}
