package encode

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncode(t *testing.T) {
	got := Encode([]byte("hello"), "text/plain")
	want := "data:text/plain;base64,aGVsbG8="
	if got != want {
		t.Errorf("Encode = %q, want %q", got, want)
	}
}

func TestEncodeFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := EncodeFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// .txt resolves to a text/plain content type; the payload is base64("hi").
	if !strings.HasPrefix(got, "data:text/plain") || !strings.HasSuffix(got, ",aGk=") {
		t.Errorf("EncodeFile = %q", got)
	}
}

func TestEncodeFileMissing(t *testing.T) {
	if _, err := EncodeFile(filepath.Join(t.TempDir(), "nope.txt")); err == nil {
		t.Error("expected error for missing file")
	}
}

func TestEncodeImage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	tests := []struct {
		format     ImageFormat
		wantPrefix string
	}{
		{FormatJPEG, "data:image/jpeg;base64,"},
		{FormatPNG, "data:image/png;base64,"},
		{"", "data:image/jpeg;base64,"}, // empty defaults to JPEG
	}
	for _, tt := range tests {
		got, err := EncodeImage(img, tt.format)
		if err != nil {
			t.Fatalf("EncodeImage(%q): %v", tt.format, err)
		}
		if !strings.HasPrefix(got, tt.wantPrefix) {
			t.Errorf("EncodeImage(%q) prefix = %q, want %q", tt.format, got[:min(40, len(got))], tt.wantPrefix)
		}
	}
}

func TestEncodeImageUnsupported(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	if _, err := EncodeImage(img, "gif"); err == nil {
		t.Error("expected error for unsupported format")
	}
}
