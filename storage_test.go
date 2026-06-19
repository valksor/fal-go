package fal

import (
	"strings"
	"testing"
)

func TestLifecycleJSONSymbolic(t *testing.T) {
	s := &StorageSettings{ExpiresIn: Expire1h}
	got, ok, err := s.lifecycleJSON()
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if !strings.Contains(got, `"expiration_duration_seconds":3600`) {
		t.Errorf("lifecycle JSON = %s, want 3600 seconds", got)
	}
}

func TestLifecycleJSONExplicitSeconds(t *testing.T) {
	// The integer form (Python's int ObjectExpiration) maps straight through.
	s := &StorageSettings{ExpiresInSeconds: 4242}
	got, ok, err := s.lifecycleJSON()
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if !strings.Contains(got, `"expiration_duration_seconds":4242`) {
		t.Errorf("lifecycle JSON = %s, want 4242 seconds", got)
	}
}

func TestLifecycleJSONInvalidSeconds(t *testing.T) {
	if _, _, err := (&StorageSettings{ExpiresInSeconds: -5}).lifecycleJSON(); err == nil {
		t.Error("expected error for negative ExpiresInSeconds")
	}
}

func TestLifecycleJSONNeverOmits(t *testing.T) {
	if _, ok, err := (&StorageSettings{ExpiresIn: ExpireNever}).lifecycleJSON(); ok || err != nil {
		t.Errorf("never should omit the header: ok=%v err=%v", ok, err)
	}
	if _, ok, _ := (*StorageSettings)(nil).lifecycleJSON(); ok {
		t.Error("nil settings should omit the header")
	}
}

func TestLifecycleJSONInvalidSymbolic(t *testing.T) {
	if _, _, err := (&StorageSettings{ExpiresIn: "5m"}).lifecycleJSON(); err == nil {
		t.Error("expected error for unsupported symbolic expiration")
	}
}
