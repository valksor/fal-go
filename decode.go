package fal

import (
	"encoding/json"
	"io"
	"net/http"
)

// As decodes a dynamic result (as returned by Run/Subscribe/Result) into a typed
// value via a JSON round-trip. It is a Go-idiomatic convenience over the
// Python-parity any return type.
//
//	out, err := fal.As[MyResult](result)
func As[T any](result any) (T, error) {
	var out T
	b, err := json.Marshal(result)
	if err != nil {
		return out, &Error{Message: "fal: re-encoding result: " + err.Error()}
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return out, &Error{Message: "fal: decoding result: " + err.Error()}
	}
	return out, nil
}

// readAll reads a response body, wrapping read errors as *Error.
func readAll(resp *http.Response) ([]byte, error) {
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, &Error{Message: "fal: reading response: " + err.Error()}
	}
	return data, nil
}
