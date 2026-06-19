package fal

import "testing"

func TestGetHandleDropsAppPath(t *testing.T) {
	// from_request_id builds the queue base from namespace/owner/alias only; any
	// trailing app path on the endpoint id is dropped.
	c := New(WithKey("k"))
	c.core.QueueBase = "https://queue.example"
	h, err := c.GetHandle("fal-ai/fast-sdxl/txt2img", "req-9")
	if err != nil {
		t.Fatal(err)
	}
	want := "https://queue.example/fal-ai/fast-sdxl/requests/req-9"
	if h.ResponseURL != want {
		t.Errorf("ResponseURL = %q, want %q", h.ResponseURL, want)
	}
	if h.StatusURL != want+"/status" || h.CancelURL != want+"/cancel" {
		t.Errorf("status/cancel URLs = %q / %q", h.StatusURL, h.CancelURL)
	}
}
