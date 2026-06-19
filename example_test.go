package fal_test

import (
	"context"
	"fmt"

	fal "github.com/valksor/fal-go"
)

// Subscribe submits a request and blocks until the result is ready, reporting
// queue progress through a callback.
func ExampleSubscribe() { //nolint:testableexamples // illustrative network call; no deterministic output to assert
	ctx := context.Background()
	result, err := fal.Subscribe(
		ctx, "fal-ai/fast-sdxl",
		map[string]any{"prompt": "a cat riding a bicycle"},
		fal.WithLogs(true),
		fal.OnQueueUpdate(func(s fal.Status) {
			switch v := s.(type) {
			case fal.Queued:
				fmt.Println("queued at", v.Position)
			case fal.InProgress:
				fmt.Println("in progress")
			case fal.Completed:
				fmt.Println("done")
			}
		}),
	)
	if err != nil {
		panic(err)
	}
	_ = result
}

// As decodes a dynamic result into a typed struct.
func ExampleAs() { //nolint:testableexamples // illustrative decode over placeholder data; no deterministic output to assert
	type sdxlResult struct {
		Images []struct {
			URL string `json:"url"`
		} `json:"images"`
	}
	var raw any // returned by Run/Subscribe/Result
	out, err := fal.As[sdxlResult](raw)
	if err != nil {
		panic(err)
	}
	_ = out
}

// Stream consumes Server-Sent Events; break-on-error is mandatory.
func ExampleClient_Stream() { //nolint:testableexamples // illustrative network stream; no deterministic output to assert
	ctx := context.Background()
	c := fal.New()
	for event, err := range c.Stream(ctx, "fal-ai/some-streaming-app", map[string]any{}) {
		if err != nil {
			fmt.Println("stream error:", err)

			break
		}
		fmt.Println(event)
	}
}
