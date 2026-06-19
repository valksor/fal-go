package fal

import (
	"strings"
	"testing"
)

func TestParseAppID(t *testing.T) {
	tests := []struct {
		in   string
		want AppID
	}{
		{"fal-ai/fast-sdxl", AppID{Owner: "fal-ai", Alias: "fast-sdxl"}},
		{"fal-ai/fast-sdxl/txt2img", AppID{Owner: "fal-ai", Alias: "fast-sdxl", Path: "txt2img"}},
		{"workflows/user/app", AppID{Namespace: "workflows", Owner: "user", Alias: "app"}},
		{"comfy/user/app/extra", AppID{Namespace: "comfy", Owner: "user", Alias: "app", Path: "extra"}},
		{"110602490-lcm", AppID{Owner: "110602490", Alias: "lcm"}},
	}
	for _, tt := range tests {
		got, err := ParseAppID(tt.in)
		if err != nil {
			t.Fatalf("ParseAppID(%q): %v", tt.in, err)
		}
		if got != tt.want {
			t.Errorf("ParseAppID(%q) = %+v, want %+v", tt.in, got, tt.want)
		}
	}
}

func TestParseAppIDInvalid(t *testing.T) {
	// "foo-bar" has a non-numeric owner, so (unlike the legacy "1234-alias" form)
	// it is NOT split on the dash and is rejected, matching the Python regex.
	for _, in := range []string{"single", "foo-bar", "workflows/onlyone", "owner/", "/alias", " ", "workflows/o/"} {
		if _, err := ParseAppID(in); err == nil {
			t.Errorf("ParseAppID(%q) expected error", in)
		}
	}
}

func TestGetHandleDropsAppPath(t *testing.T) {
	// from_request_id builds the queue base from namespace/owner/alias only; any
	// trailing app path on the endpoint id is dropped.
	c := New(WithKey("k"))
	c.queueBase = "https://queue.example"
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

func TestPathSegmentsEscaping(t *testing.T) {
	// A crafted path component must be percent-escaped, not allowed to inject a
	// query string or a new path segment boundary.
	app := AppID{Owner: "owner", Alias: "alias", Path: "a b?x=1"}
	got := joinPath(app.pathSegments(), "/stream")
	if strings.Contains(got, "?") || strings.Contains(got, " ") {
		t.Errorf("joinPath leaked raw characters: %q", got)
	}
	if !strings.HasSuffix(got, "/stream") {
		t.Errorf("joinPath did not append sub-path: %q", got)
	}
}

func TestJoinPath(t *testing.T) {
	segs := []string{"fal-ai", "fast-sdxl"}
	if got := joinPath(segs, ""); got != "fal-ai/fast-sdxl" {
		t.Errorf("joinPath empty extra = %q", got)
	}
	if got := joinPath(segs, "/stream"); got != "fal-ai/fast-sdxl/stream" {
		t.Errorf("joinPath /stream = %q", got)
	}
}
