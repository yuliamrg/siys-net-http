package pool

import (
	"errors"
	"sync/atomic"
	"testing"
)

func TestMapKeepsOrderAndLimitsConcurrency(t *testing.T) {
	var running, peak atomic.Int32
	items := make([]int, 20)
	for i := range items {
		items[i] = i
	}
	out, err := Map(items, 3, func(n int) (int, error) {
		now := running.Add(1)
		for {
			old := peak.Load()
			if now <= old || peak.CompareAndSwap(old, now) {
				break
			}
		}
		running.Add(-1)
		return n * 2, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range out {
		if v != i*2 {
			t.Fatalf("out[%d] = %d", i, v)
		}
	}
	if peak.Load() > 3 {
		t.Fatalf("concurrencia = %d", peak.Load())
	}
}

func TestMapStopsAfterFirstError(t *testing.T) {
	boom := errors.New("boom")
	var calls atomic.Int32
	_, err := Map([]int{1, 2, 3, 4, 5}, 1, func(n int) (int, error) {
		calls.Add(1)
		if n == 2 {
			return 0, boom
		}
		return n, nil
	})
	if !errors.Is(err, boom) || calls.Load() != 2 {
		t.Fatalf("err = %v, llamadas = %d", err, calls.Load())
	}
	if out, err := Map([]int{}, 0, func(int) (int, error) { return 0, nil }); err != nil || len(out) != 0 {
		t.Fatal("una lista vacía no hace nada")
	}
}
