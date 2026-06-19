package appid

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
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
		got, err := Parse(tt.in)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tt.in, err)
		}
		if got != tt.want {
			t.Errorf("Parse(%q) = %+v, want %+v", tt.in, got, tt.want)
		}
	}
}

func TestParseInvalid(t *testing.T) {
	// "foo-bar" has a non-numeric owner, so (unlike the legacy "1234-alias" form)
	// it is NOT split on the dash and is rejected, matching the Python regex.
	for _, in := range []string{"single", "foo-bar", "workflows/onlyone", "owner/", "/alias", " ", "workflows/o/"} {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) expected error", in)
		}
	}
}

func TestPathSegmentsEscaping(t *testing.T) {
	// A crafted path component must be percent-escaped, not allowed to inject a
	// query string or a new path segment boundary.
	app := AppID{Owner: "owner", Alias: "alias", Path: "a b?x=1"}
	got := JoinPath(app.PathSegments(), "/stream")
	if strings.Contains(got, "?") || strings.Contains(got, " ") {
		t.Errorf("JoinPath leaked raw characters: %q", got)
	}
	if !strings.HasSuffix(got, "/stream") {
		t.Errorf("JoinPath did not append sub-path: %q", got)
	}
}

func TestJoinPath(t *testing.T) {
	segs := []string{"fal-ai", "fast-sdxl"}
	if got := JoinPath(segs, ""); got != "fal-ai/fast-sdxl" {
		t.Errorf("JoinPath empty extra = %q", got)
	}
	if got := JoinPath(segs, "/stream"); got != "fal-ai/fast-sdxl/stream" {
		t.Errorf("JoinPath /stream = %q", got)
	}
}
