package idlock

import (
	"sync"
	"testing"
	"time"
)

func TestTryLockIsPerID(t *testing.T) {
	r := New()
	if !r.TryLock("a") {
		t.Fatal("a free lock was not acquired")
	}
	if r.TryLock("a") {
		t.Fatal("a held lock was acquired twice")
	}
	if !r.TryLock("b") {
		t.Fatal("another sandbox's lock was blocked by a")
	}
	r.Unlock("a")
	if !r.TryLock("a") {
		t.Fatal("a released lock could not be taken again")
	}
}

func TestLockWaitsForTheHolder(t *testing.T) {
	r := New()
	r.Lock("a")
	got := make(chan struct{})
	go func() {
		r.Lock("a")
		close(got)
		r.Unlock("a")
	}()
	select {
	case <-got:
		t.Fatal("Lock returned while another holder had it")
	case <-time.After(50 * time.Millisecond):
	}
	r.Unlock("a")
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("Lock never returned after Unlock")
	}
}

func TestConcurrentFirstUseSharesOneMutex(t *testing.T) {
	r := New()
	var wg sync.WaitGroup
	var mu sync.Mutex
	inside, maxInside := 0, 0
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.Lock("same")
			mu.Lock()
			inside++
			if inside > maxInside {
				maxInside = inside
			}
			mu.Unlock()
			time.Sleep(time.Millisecond)
			mu.Lock()
			inside--
			mu.Unlock()
			r.Unlock("same")
		}()
	}
	wg.Wait()
	if maxInside != 1 {
		t.Fatalf("%d goroutines held the same id's lock at once", maxInside)
	}
}
