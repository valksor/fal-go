package storage

import (
	"strings"
	"testing"
)

func TestLifecycleJSONSymbolic(t *testing.T) {
	s := &Settings{ExpiresIn: Expire1h}
	got, ok, err := s.LifecycleJSON()
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if !strings.Contains(got, `"expiration_duration_seconds":3600`) {
		t.Errorf("lifecycle JSON = %s, want 3600 seconds", got)
	}
}

func TestLifecycleJSONExplicitSeconds(t *testing.T) {
	// The integer form (Python's int ObjectExpiration) maps straight through.
	s := &Settings{ExpiresInSeconds: 4242}
	got, ok, err := s.LifecycleJSON()
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if !strings.Contains(got, `"expiration_duration_seconds":4242`) {
		t.Errorf("lifecycle JSON = %s, want 4242 seconds", got)
	}
}

func TestLifecycleJSONInvalidSeconds(t *testing.T) {
	if _, _, err := (&Settings{ExpiresInSeconds: -5}).LifecycleJSON(); err == nil {
		t.Error("expected error for negative ExpiresInSeconds")
	}
}

func TestLifecycleJSONNeverOmits(t *testing.T) {
	if _, ok, err := (&Settings{ExpiresIn: ExpireNever}).LifecycleJSON(); ok || err != nil {
		t.Errorf("never should omit the header: ok=%v err=%v", ok, err)
	}
	if _, ok, _ := (*Settings)(nil).LifecycleJSON(); ok {
		t.Error("nil settings should omit the header")
	}
}

func TestLifecycleJSONInvalidSymbolic(t *testing.T) {
	if _, _, err := (&Settings{ExpiresIn: "5m"}).LifecycleJSON(); err == nil {
		t.Error("expected error for unsupported symbolic expiration")
	}
}
