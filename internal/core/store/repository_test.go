package store

import (
	"sync"
	"testing"
)

type sampleState struct {
	Order []string
}

func TestRepositoryConcurrentSafety(t *testing.T) {
	repo := NewRepository(sampleState{Order: []string{"claude"}}, func(s sampleState) sampleState {
		return sampleState{Order: append([]string(nil), s.Order...)}
	})

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			snap := repo.Snapshot()
			if len(snap.Order) == 0 {
				t.Errorf("unexpected empty snapshot")
			}
			snap.Order[0] = "mutated-local-copy"
		}()
		go func() {
			defer wg.Done()
			repo.Update(func(s *sampleState) {
				s.Order = []string{"claude", "codex"}
			})
		}()
	}
	wg.Wait()

	final := repo.Snapshot()
	if len(final.Order) != 2 || final.Order[0] != "claude" {
		t.Fatalf("snapshot isolation violated: %+v", final.Order)
	}
}
