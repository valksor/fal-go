package fal

import (
	"image"
	"strings"
	"testing"
)

// testImage returns a tiny opaque image usable by the image encoders.
func testImage() image.Image {
	return image.NewRGBA(image.Rect(0, 0, 1, 1))
}

func TestEncodeImageFormats(t *testing.T) {
	tests := []struct {
		name       string
		format     ImageFormat
		wantPrefix string // empty means an error is expected
	}{
		{"empty defaults to jpeg", "", "data:image/jpeg;base64,"},
		{"explicit jpeg", FormatJPEG, "data:image/jpeg;base64,"},
		{"explicit png", FormatPNG, "data:image/png;base64,"},
		{"unknown format errors", ImageFormat("gif"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uri, err := EncodeImage(testImage(), tt.format)
			if tt.wantPrefix == "" {
				if err == nil {
					t.Fatalf("expected error for format %q, got URI %q", tt.format, uri)
				}

				return
			}
			if err != nil {
				t.Fatalf("EncodeImage(%q) error: %v", tt.format, err)
			}
			if !strings.HasPrefix(uri, tt.wantPrefix) {
				t.Errorf("EncodeImage(%q) = %q, want prefix %q", tt.format, truncate(uri), tt.wantPrefix)
			}
		})
	}
}

// truncate shortens a data URI for readable failure messages.
func truncate(s string) string {
	if len(s) > 40 {
		return s[:40] + "..."
	}

	return s
}
