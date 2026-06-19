package fal

import "testing"

func TestParseStatus(t *testing.T) {
	q, err := parseStatus([]byte(`{"status":"IN_QUEUE","queue_position":3}`))
	if err != nil {
		t.Fatal(err)
	}
	if qq, ok := q.(Queued); !ok || qq.Position != 3 {
		t.Errorf("got %+v, want Queued{3}", q)
	}

	p, err := parseStatus([]byte(`{"status":"IN_PROGRESS","logs":[{"message":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if pp, ok := p.(InProgress); !ok || len(pp.Logs) != 1 {
		t.Errorf("got %+v, want InProgress with 1 log", p)
	}

	c, err := parseStatus([]byte(`{"status":"COMPLETED","metrics":{"t":1.0},"error":"boom","error_type":"X"}`))
	if err != nil {
		t.Fatal(err)
	}
	cc, ok := c.(Completed)
	if !ok || cc.Error != "boom" || cc.ErrorType != "X" || cc.Metrics["t"] != 1.0 {
		t.Errorf("got %+v, want Completed with error", c)
	}
}

func TestParseStatusUnknown(t *testing.T) {
	if _, err := parseStatus([]byte(`{"status":"WAT"}`)); err == nil {
		t.Error("expected error for unknown status")
	}
}
