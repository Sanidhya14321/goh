package task

import "testing"

func TestRoundHalf(t *testing.T) {
	for in, want := range map[float64]int{1.4: 1, 1.6: 2, -1.6: -2, 2.5: 2, 3.5: 4} {
		if got := RoundHalf(in); got != want {
			t.Errorf("RoundHalf(%v) = %d, want %d", in, got, want)
		}
	}
}
