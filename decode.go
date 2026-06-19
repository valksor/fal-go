package fal

import "encoding/json"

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
