package ai

import (
	"sync"
	"testing"

	"github.com/google/uuid"
)

func TestEnrichmentRetryTracking(t *testing.T) {
	svc := NewService("", "", "", nil, nil)
	id := uuid.New()

	if !svc.consumeRetryOnce(id) {
		t.Fatal("first consumeRetryOnce should return true (allow 1 retry)")
	}
	if svc.consumeRetryOnce(id) {
		t.Fatal("second consumeRetryOnce should return false (mark failed)")
	}
	if _, exists := svc.retryCounts[id]; exists {
		t.Fatal("entry should be deleted after second consumeRetryOnce")
	}

	// Clearing after success allows a future manual re-enrich to retry once again.
	id2 := uuid.New()
	if !svc.consumeRetryOnce(id2) {
		t.Fatal("expected initial retry for id2")
	}
	svc.clearRetryCount(id2)
	if _, exists := svc.retryCounts[id2]; exists {
		t.Fatal("clearRetryCount should remove map entry")
	}
	if !svc.consumeRetryOnce(id2) {
		t.Fatal("expected retry again after clearRetryCount")
	}

	// Concurrent safety under -race.
	var wg sync.WaitGroup
	shared := uuid.New()
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = svc.consumeRetryOnce(shared)
		}()
	}
	wg.Wait()
}
