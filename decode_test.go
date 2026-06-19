package fal

import (
	"errors"
	"testing"
)

func TestAsValidDecode(t *testing.T) {
	t.Parallel()
	type result struct {
		URL string `json:"url"`
	}
	input := map[string]any{"url": "https://example.com/image.png"}
	got, err := As[result](input)
	if err != nil {
		t.Fatalf("As: %v", err)
	}
	if got.URL != "https://example.com/image.png" {
		t.Errorf("URL = %q, want %q", got.URL, "https://example.com/image.png")
	}
}

func TestAsTypeMismatch(t *testing.T) {
	t.Parallel()
	type result struct {
		Count int `json:"count"`
	}
	// string where int is expected causes json.Unmarshal to fail
	input := map[string]any{"count": "not-a-number"}
	_, err := As[result](input)
	if err == nil {
		t.Fatal("expected error for type mismatch, got nil")
	}
	var e *Error
	if !errors.As(err, &e) {
		t.Errorf("error type = %T, want *Error", err)
	}
}

func TestAsSlice(t *testing.T) {
	t.Parallel()
	input := []any{"a", "b", "c"}
	got, err := As[[]string](input)
	if err != nil {
		t.Fatalf("As slice: %v", err)
	}
	if len(got) != 3 || got[0] != "a" || got[2] != "c" {
		t.Errorf("slice = %v", got)
	}
}

func TestAsScalar(t *testing.T) {
	t.Parallel()
	got, err := As[string]("hello")
	if err != nil {
		t.Fatalf("As scalar: %v", err)
	}
	if got != "hello" {
		t.Errorf("got = %q, want %q", got, "hello")
	}
}

func TestAsNilInput(t *testing.T) {
	t.Parallel()
	type result struct {
		URL string `json:"url"`
	}
	// nil marshals to JSON null; struct gets zero value without error
	got, err := As[result](nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.URL != "" {
		t.Errorf("URL = %q, want empty", got.URL)
	}
}

func TestAsUnmarshalable(t *testing.T) {
	t.Parallel()
	// json.Marshal succeeds on a chan, but Unmarshal into chan fails
	type result struct {
		Ch chan int `json:"ch"`
	}
	// A map with a channel value cannot be marshaled
	type badInput struct {
		Ch chan int
	}
	_, err := As[result](badInput{Ch: make(chan int)})
	// marshal of chan int returns an error
	if err == nil {
		t.Fatal("expected error for unmarshalable input, got nil")
	}
}
