//go:build ignore

// Command subscribe is a live smoke test for the fal-go SDK.
//
// Run it with a real key (prefer a .env file or direnv over an inline
// assignment, which lands in shell history):
//
//	FAL_KEY=... go run ./_examples/subscribe
package main

import (
	"context"
	"fmt"
	"log"

	fal "github.com/valksor/fal-go"
)

func main() {
	ctx := context.Background()
	result, err := fal.Subscribe(
		ctx, "fal-ai/fast-sdxl",
		map[string]any{"prompt": "a serene mountain lake at dawn"},
		fal.WithLogs(true),
		fal.OnQueueUpdate(func(s fal.Status) {
			switch v := s.(type) {
			case fal.Queued:
				fmt.Printf("queued (position %d)\n", v.Position)
			case fal.InProgress:
				fmt.Println("in progress...")
			case fal.Completed:
				fmt.Println("completed")
			}
		}),
	)
	if err != nil {
		log.Fatal(err)
	}
	if m, ok := result.(map[string]any); !ok || len(m) == 0 {
		log.Fatalf("expected a non-empty result, got %v", result)
	}
	fmt.Printf("result: %v\n", result)
}
