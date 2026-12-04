package metrics

import (
	"math"
	"testing"
)

func TestCostUsesLongestPrefix(t *testing.T) {
	// gpt-4o-mini must not be priced as gpt-4o.
	got := Cost("gpt-4o-mini-2024-07-18", 1_000_000, 1_000_000)
	if math.Abs(got-0.75) > 1e-9 {
		t.Fatalf("cost = %v, want 0.75", got)
	}
	if Cost("unknown-model", 1000, 1000) != 0 {
		t.Fatal("unknown model should cost 0")
	}
}
