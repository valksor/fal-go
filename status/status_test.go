package status

import (
	"testing"
)

// TestIsStatusMarkers calls the unexported marker methods on each concrete type
// so they register as covered. The methods are empty by design (sealed interface),
// so this is white-box coverage only.
func TestIsStatusMarkers(t *testing.T) {
	t.Parallel()

	Queued{Position: 1}.isStatus()
	InProgress{}.isStatus()
	Completed{}.isStatus()
}

func TestParseInvalidJSON(t *testing.T) {
	t.Parallel()

	if _, err := Parse([]byte(`{not json`)); err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestParse(t *testing.T) {
	q, err := Parse([]byte(`{"status":"IN_QUEUE","queue_position":3}`))
	if err != nil {
		t.Fatal(err)
	}
	if qq, ok := q.(Queued); !ok || qq.Position != 3 {
		t.Errorf("got %+v, want Queued{3}", q)
	}

	p, err := Parse([]byte(`{"status":"IN_PROGRESS","logs":[{"message":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if pp, ok := p.(InProgress); !ok || len(pp.Logs) != 1 {
		t.Errorf("got %+v, want InProgress with 1 log", p)
	}

	c, err := Parse([]byte(`{"status":"COMPLETED","metrics":{"t":1.0},"error":"boom","error_type":"X"}`))
	if err != nil {
		t.Fatal(err)
	}
	cc, ok := c.(Completed)
	if !ok || cc.Error != "boom" || cc.ErrorType != "X" || cc.Metrics["t"] != 1.0 {
		t.Errorf("got %+v, want Completed with error", c)
	}
}

func TestParseUnknown(t *testing.T) {
	if _, err := Parse([]byte(`{"status":"WAT"}`)); err == nil {
		t.Error("expected error for unknown status")
	}
}
