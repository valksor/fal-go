package fal

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// queueServer is a stateful fake of the fal queue for one request id.
func queueServer(t *testing.T, statuses []string, resultSleep time.Duration) *httptest.Server {
	t.Helper()
	var statusCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /fal-ai/fast-sdxl", func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host + "/fal-ai/fast-sdxl/requests/req-1"
		_, _ = fmt.Fprintf(w, `{"request_id":"req-1","response_url":%q,"status_url":%q,"cancel_url":%q}`,
			base, base+"/status", base+"/cancel")
	})
	mux.HandleFunc("GET /fal-ai/fast-sdxl/requests/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		i := int(statusCalls.Add(1)) - 1
		if i >= len(statuses) {
			i = len(statuses) - 1
		}
		switch statuses[i] {
		case "IN_QUEUE":
			_, _ = w.Write([]byte(`{"status":"IN_QUEUE","queue_position":1}`))
		case "IN_PROGRESS":
			_, _ = w.Write([]byte(`{"status":"IN_PROGRESS"}`))
		default:
			_, _ = w.Write([]byte(`{"status":"COMPLETED","metrics":{}}`))
		}
	})
	mux.HandleFunc("GET /fal-ai/fast-sdxl/requests/{id}", func(w http.ResponseWriter, r *http.Request) {
		if resultSleep > 0 {
			time.Sleep(resultSleep)
		}
		w.Write([]byte(`{"image":"ok"}`))
	})
	mux.HandleFunc("PUT /fal-ai/fast-sdxl/requests/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {})

	return httptest.NewServer(mux)
}

func TestSubscribeClientTimeoutSetsStartTimeoutHeader(t *testing.T) {
	// A client_timeout > 1s also bounds the server-side queue wait via the
	// X-Fal-Request-Timeout header, mirroring the Python client.
	var gotTimeout string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /fal-ai/fast-sdxl", func(w http.ResponseWriter, r *http.Request) {
		gotTimeout = r.Header.Get("X-Fal-Request-Timeout")
		base := "http://" + r.Host + "/fal-ai/fast-sdxl/requests/req-1"
		_, _ = fmt.Fprintf(w, `{"request_id":"req-1","response_url":%q,"status_url":%q,"cancel_url":%q}`,
			base, base+"/status", base+"/cancel")
	})
	mux.HandleFunc("GET /fal-ai/fast-sdxl/requests/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"COMPLETED","metrics":{}}`))
	})
	mux.HandleFunc("GET /fal-ai/fast-sdxl/requests/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"image":"ok"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := testClient(t, srv)

	if _, err := c.Subscribe(context.Background(), "fal-ai/fast-sdxl", map[string]any{},
		WithInterval(time.Millisecond), WithClientTimeout(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	if gotTimeout != "5" {
		t.Errorf("X-Fal-Request-Timeout = %q, want 5", gotTimeout)
	}
}

func TestSubscribeCallbackSequence(t *testing.T) {
	srv := queueServer(t, []string{"IN_QUEUE", "IN_PROGRESS", "COMPLETED"}, 0)
	defer srv.Close()
	c := testClient(t, srv)

	var seq []string
	res, err := c.Subscribe(
		context.Background(), "fal-ai/fast-sdxl", map[string]any{"prompt": "x"},
		WithInterval(time.Millisecond),
		OnEnqueue(func(id string) { seq = append(seq, "enqueue:"+id) }),
		OnQueueUpdate(func(s Status) {
			switch s.(type) {
			case Queued:
				seq = append(seq, "update:IN_QUEUE")
			case InProgress:
				seq = append(seq, "update:IN_PROGRESS")
			case Completed:
				seq = append(seq, "update:COMPLETED")
			}
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"enqueue:req-1", "update:IN_QUEUE", "update:IN_PROGRESS", "update:COMPLETED"}
	if fmt.Sprint(seq) != fmt.Sprint(want) {
		t.Errorf("callback sequence = %v, want %v", seq, want)
	}
	m, _ := res.(map[string]any)
	if m["image"] != "ok" {
		t.Errorf("result = %v", res)
	}
}

// The client timeout firing in the poll->result window must not fail an
// already-completed job; the result GET runs on a detached context.
func TestSubscribeTimeoutAfterCompleted(t *testing.T) {
	// The result handler sleeps far longer than the client timeout; because the
	// first poll returns COMPLETED immediately and the result GET runs on a
	// detached context, the call must still succeed. The wide margin (300ms sleep
	// vs 100ms timeout) keeps the assertion robust on slow CI.
	srv := queueServer(t, []string{"COMPLETED"}, 300*time.Millisecond)
	defer srv.Close()
	c := testClient(t, srv)

	res, err := c.Subscribe(context.Background(), "fal-ai/fast-sdxl", map[string]any{},
		WithInterval(time.Millisecond), WithClientTimeout(100*time.Millisecond))
	if err != nil {
		t.Fatalf("expected success despite tight client timeout, got %v", err)
	}
	if m, _ := res.(map[string]any); m["image"] != "ok" {
		t.Errorf("result = %v", res)
	}
}

func TestSubscribeCompletedWithError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /fal-ai/fast-sdxl", func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host + "/fal-ai/fast-sdxl/requests/req-1"
		_, _ = fmt.Fprintf(w, `{"request_id":"req-1","response_url":%q,"status_url":%q,"cancel_url":%q}`,
			base, base+"/status", base+"/cancel")
	})
	mux.HandleFunc("GET /fal-ai/fast-sdxl/requests/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"COMPLETED","error":"model exploded","error_type":"RuntimeError"}`))
	})
	resultHit := false
	mux.HandleFunc("GET /fal-ai/fast-sdxl/requests/{id}", func(w http.ResponseWriter, r *http.Request) {
		resultHit = true
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := testClient(t, srv)

	_, err := c.Subscribe(context.Background(), "fal-ai/fast-sdxl", map[string]any{}, WithInterval(time.Millisecond))
	if err == nil {
		t.Fatal("expected error from COMPLETED-with-error status")
	}
	if resultHit {
		t.Error("must not fetch result when the request completed with an error")
	}
}

func TestSubscribeContextCanceled(t *testing.T) {
	// Never completes; cancel the parent context mid-poll. With no client timeout,
	// the raw context.Canceled must propagate (not a *TimeoutError).
	srv := queueServer(t, []string{"IN_PROGRESS"}, 0)
	defer srv.Close()
	c := testClient(t, srv)

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	_, err := c.Subscribe(ctx, "fal-ai/fast-sdxl", map[string]any{}, WithInterval(5*time.Millisecond))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %T: %v", err, err)
	}
}

func TestSubscribeClientTimeout(t *testing.T) {
	// Never completes -> client timeout fires while polling.
	srv := queueServer(t, []string{"IN_PROGRESS"}, 0)
	defer srv.Close()
	c := testClient(t, srv)

	_, err := c.Subscribe(context.Background(), "fal-ai/fast-sdxl", map[string]any{},
		WithInterval(5*time.Millisecond), WithClientTimeout(30*time.Millisecond))
	var te *TimeoutError
	if !errors.As(err, &te) {
		t.Fatalf("expected *TimeoutError, got %T: %v", err, err)
	}
	if te.RequestID != "req-1" {
		t.Errorf("timeout error request id = %q", te.RequestID)
	}
}

func TestSubmitAndResult(t *testing.T) {
	srv := queueServer(t, []string{"COMPLETED"}, 0)
	defer srv.Close()
	c := testClient(t, srv)

	h, err := c.Submit(context.Background(), "fal-ai/fast-sdxl", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if h.RequestID != "req-1" {
		t.Errorf("request id = %q", h.RequestID)
	}
	res, err := h.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := res.(map[string]any); m["image"] != "ok" {
		t.Errorf("result = %v", res)
	}
}

// IterEvents yields one Status per poll and stops after Completed.
func TestIterEventsSequence(t *testing.T) {
	srv := queueServer(t, []string{"IN_QUEUE", "IN_PROGRESS", "COMPLETED"}, 0)
	defer srv.Close()
	c := testClient(t, srv)

	h, err := c.Submit(context.Background(), "fal-ai/fast-sdxl", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}

	var got []Status
	for st, err := range h.IterEvents(context.Background(), false, time.Millisecond) {
		if err != nil {
			t.Fatalf("IterEvents yielded error: %v", err)
		}
		got = append(got, st)
	}
	// One yield per poll: length 3 also pins that iteration stopped after Completed.
	if len(got) != 3 {
		t.Fatalf("yielded %d statuses, want 3: %v", len(got), got)
	}
	if _, ok := got[0].(Queued); !ok {
		t.Errorf("got[0] = %T, want Queued", got[0])
	}
	if _, ok := got[1].(InProgress); !ok {
		t.Errorf("got[1] = %T, want InProgress", got[1])
	}
	if _, ok := got[2].(Completed); !ok {
		t.Errorf("got[2] = %T, want Completed", got[2])
	}
}

// Breaking out of the range loop stops polling: because IterEvents is a
// synchronous pull iterator, no further status poll fires after the break.
func TestIterEventsEarlyBreak(t *testing.T) {
	var statusCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /fal-ai/fast-sdxl", func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host + "/fal-ai/fast-sdxl/requests/req-1"
		_, _ = fmt.Fprintf(w, `{"request_id":"req-1","response_url":%q,"status_url":%q,"cancel_url":%q}`,
			base, base+"/status", base+"/cancel")
	})
	mux.HandleFunc("GET /fal-ai/fast-sdxl/requests/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		statusCalls.Add(1)
		w.Write([]byte(`{"status":"IN_PROGRESS"}`)) // never completes
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := testClient(t, srv)

	h, err := c.Submit(context.Background(), "fal-ai/fast-sdxl", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}

	for range h.IterEvents(context.Background(), false, time.Millisecond) {
		break // stop after the first event
	}
	if got := statusCalls.Load(); got != 1 {
		t.Errorf("status polled %d times after early break, want 1", got)
	}
}

// A context canceled before iteration surfaces the cancellation as the yielded error.
func TestIterEventsCanceledContext(t *testing.T) {
	srv := queueServer(t, []string{"IN_PROGRESS"}, 0)
	defer srv.Close()
	c := testClient(t, srv)

	h, err := c.Submit(context.Background(), "fal-ai/fast-sdxl", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var gotErr error
	var yields int
	for _, err := range h.IterEvents(ctx, false, time.Millisecond) {
		yields++
		gotErr = err
	}
	if yields != 1 {
		t.Fatalf("yielded %d times, want 1", yields)
	}
	if !errors.Is(gotErr, context.Canceled) {
		t.Errorf("yielded error = %v, want context.Canceled", gotErr)
	}
}

// Get must surface a COMPLETED-with-error status and never fetch the result.
func TestGetCompletedWithError(t *testing.T) {
	var resultHit atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("POST /fal-ai/fast-sdxl", func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host + "/fal-ai/fast-sdxl/requests/req-1"
		_, _ = fmt.Fprintf(w, `{"request_id":"req-1","response_url":%q,"status_url":%q,"cancel_url":%q}`,
			base, base+"/status", base+"/cancel")
	})
	mux.HandleFunc("GET /fal-ai/fast-sdxl/requests/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"COMPLETED","error":"boom","error_type":"RuntimeError"}`))
	})
	mux.HandleFunc("GET /fal-ai/fast-sdxl/requests/{id}", func(w http.ResponseWriter, r *http.Request) {
		resultHit.Store(true)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := testClient(t, srv)

	h, err := c.Submit(context.Background(), "fal-ai/fast-sdxl", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Get(context.Background()); err == nil {
		t.Fatal("expected error from COMPLETED-with-error status")
	}
	if resultHit.Load() {
		t.Error("must not fetch result when the request completed with an error")
	}
}

// A non-retryable failure on the result fetch surfaces as *HTTPError. 500 is not
// in the retry set (retry.go: 408/409/429 always; 502/503/504 only under the
// ingress heuristic), so it fails on the first attempt with no backoff loop.
func TestGetResultFetchError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /fal-ai/fast-sdxl", func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host + "/fal-ai/fast-sdxl/requests/req-1"
		_, _ = fmt.Fprintf(w, `{"request_id":"req-1","response_url":%q,"status_url":%q,"cancel_url":%q}`,
			base, base+"/status", base+"/cancel")
	})
	mux.HandleFunc("GET /fal-ai/fast-sdxl/requests/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"COMPLETED","metrics":{}}`))
	})
	mux.HandleFunc("GET /fal-ai/fast-sdxl/requests/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := testClient(t, srv)

	h, err := c.Submit(context.Background(), "fal-ai/fast-sdxl", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.Get(context.Background())
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) {
		t.Fatalf("expected *HTTPError, got %T: %v", err, err)
	}
	if httpErr.StatusCode != http.StatusInternalServerError {
		t.Errorf("status code = %d, want 500", httpErr.StatusCode)
	}
}
