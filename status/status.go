// Package status holds the sealed queue status type and its three cases. They are
// re-exported from the top-level fal package (fal.Status, fal.Queued, ...).
package status

import (
	"encoding/json"

	"github.com/valksor/fal-go/errs"
)

// Status is the sealed result of a queue status poll. The only implementations
// are Queued, InProgress and Completed; the unexported isStatus method prevents
// other packages from adding cases, so a type switch over these three is
// effectively exhaustive.
//
//	switch s := st.(type) {
//	case status.Queued:     // s.Position
//	case status.InProgress: // s.Logs
//	case status.Completed:  // s.Metrics, s.Error
//	}
type Status interface {
	isStatus()
}

// Queued means the request is waiting in the queue. It mirrors fal_client.Queued.
type Queued struct {
	Position int
}

// InProgress means the request is executing. It mirrors fal_client.InProgress.
type InProgress struct {
	Logs []map[string]any
}

// Completed means the request has finished (successfully or with an error). It
// mirrors fal_client.Completed.
type Completed struct {
	Logs      []map[string]any
	Metrics   map[string]any
	Error     string
	ErrorType string
}

func (Queued) isStatus()     {}
func (InProgress) isStatus() {}
func (Completed) isStatus()  {}

// Parse decodes a status-endpoint payload into one of the Status types.
func Parse(data []byte) (Status, error) {
	var raw struct {
		Status        string           `json:"status"`
		QueuePosition int              `json:"queue_position"`
		Logs          []map[string]any `json:"logs"`
		Metrics       map[string]any   `json:"metrics"`
		Error         string           `json:"error"`
		ErrorType     string           `json:"error_type"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, &errs.Error{Message: "fal: decoding status: " + err.Error()}
	}
	switch raw.Status {
	case "IN_QUEUE":
		return Queued{Position: raw.QueuePosition}, nil
	case "IN_PROGRESS":
		return InProgress{Logs: raw.Logs}, nil
	case "COMPLETED":
		return Completed{Logs: raw.Logs, Metrics: raw.Metrics, Error: raw.Error, ErrorType: raw.ErrorType}, nil
	default:
		return nil, &errs.Error{Message: "fal: unknown status: " + raw.Status}
	}
}
