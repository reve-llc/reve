package integration

import (
	"errors"
	"sync"
	"testing"
)

func TestConcurrentStatusAndRetry(t *testing.T) {
	s := &Simulator{LoseResponse: true}
	p := Instruction{"same", "mock:supplier", "DOP", 1200}
	var group sync.WaitGroup
	ctx := t.Context()
	for range 20 {
		group.Go(func() {
			result, err := Submit(ctx, s, p)
			if !errors.Is(err, ErrOffline) && (err != nil || result.Reference != "mock:same") {
				t.Error(result, err)
			}
		})
	}
	group.Wait()
	if len(s.results) != 1 {
		t.Fatal(s.results)
	}
	for _, outcome := range []string{"pending", "rejected", "reversed", "settled"} {
		sim := Simulator{Outcome: outcome}
		result, err := Submit(ctx, &sim, p)
		if err != nil || result.State != outcome {
			t.Fatal(result, err)
		}
	}
}
