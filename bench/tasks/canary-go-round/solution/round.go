package task

import "math"

// RoundHalf rounds x to the nearest integer. Halves round away from zero:
// 2.5 -> 3 and -2.5 -> -3. That is the documented contract callers rely on.
func RoundHalf(x float64) int {
	return int(math.Round(x))
}
