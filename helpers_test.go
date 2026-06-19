package fal

import (
	"net/http/httptest"
	"testing"
)

// testClient returns a client whose every base URL points at the test server and
// whose credentials are a static key (so no auth resolution touches the disk).
func testClient(t *testing.T, server *httptest.Server) *Client {
	t.Helper()
	c := New(WithKey("test-key"), WithHTTPClient(server.Client()))
	c.SetBasesForTest(server.URL)

	return c
}
