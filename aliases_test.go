package fal

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAppID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		endpoint string
		wantErr  bool
	}{
		{"valid", "fal-ai/fast-sdxl", false},
		{"valid with path", "fal-ai/fast-sdxl/txt2img", false},
		{"empty", "", true},
		{"no slash", "nodash", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseAppID(tt.endpoint)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseAppID(%q) error = %v, wantErr %v", tt.endpoint, err, tt.wantErr)
			}
		})
	}
}

func TestEncode(t *testing.T) {
	t.Parallel()
	got := Encode([]byte("hello"), "text/plain")
	if !strings.HasPrefix(got, "data:text/plain;base64,") {
		t.Errorf("Encode = %q, want data:text/plain;base64, prefix", got)
	}
	if !strings.HasSuffix(got, "aGVsbG8=") {
		t.Errorf("Encode = %q, want aGVsbG8= suffix", got)
	}
}

func TestEncodeFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("world"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := EncodeFile(path)
	if err != nil {
		t.Fatalf("EncodeFile: %v", err)
	}
	if !strings.HasPrefix(got, "data:text/plain") {
		t.Errorf("EncodeFile = %q, want data:text/plain prefix", got)
	}
}

func TestEncodeFileMissing(t *testing.T) {
	t.Parallel()
	_, err := EncodeFile(filepath.Join(t.TempDir(), "nonexistent.txt"))
	if err == nil {
		t.Error("expected error for missing file, got nil")
	}
}

func TestEncodeImage(t *testing.T) {
	t.Parallel()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	tests := []struct {
		name       string
		format     ImageFormat
		wantPrefix string
	}{
		{"jpeg", FormatJPEG, "data:image/jpeg;base64,"},
		{"png", FormatPNG, "data:image/png;base64,"},
		{"empty_defaults_jpeg", "", "data:image/jpeg;base64,"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := EncodeImage(img, tt.format)
			if err != nil {
				t.Fatalf("EncodeImage(%q): %v", tt.format, err)
			}
			if !strings.HasPrefix(got, tt.wantPrefix) {
				t.Errorf("EncodeImage(%q) = %q, want prefix %q", tt.format, got[:min(50, len(got))], tt.wantPrefix)
			}
		})
	}
}

func TestEncodeImageUnsupportedFormat(t *testing.T) {
	t.Parallel()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	_, err := EncodeImage(img, "gif")
	if err == nil {
		t.Error("expected error for unsupported image format, got nil")
	}
}
