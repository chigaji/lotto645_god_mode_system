package engine

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
)

func drawProfile(nums []int) StructuralProfile {
	profile := StructuralProfile{}
	digits := make(map[int]int, 6)
	for i, n := range nums {
		profile.Sum += n
		if isOdd(n) {
			profile.OddCount++
		}
		if n <= 22 {
			profile.LowCount++
		}
		profile.ZoneCounts[zoneIndex(n)]++
		digits[n%10]++
		if i > 0 && n-nums[i-1] == 1 {
			profile.ConsecutivePairs++
		}
	}
	for _, c := range digits {
		if c > profile.MaxDigitRepeat {
			profile.MaxDigitRepeat = c
		}
	}
	return profile
}

func pairKey(a, b int) uint16 {
	return uint16(a<<8 | b)
}

func tripleKey(a, b, c int) uint32 {
	return uint32(a<<16 | b<<8 | c)
}

func normalizeMap[T comparable](m map[T]float64) {
	max := 0.0
	for _, v := range m {
		if v > max {
			max = v
		}
	}
	if max == 0 {
		return
	}
	for k, v := range m {
		m[k] = v / max
	}
}

func meanStd(vals []float64) (float64, float64) {
	mean := 0.0
	for _, v := range vals {
		mean += v
	}
	mean /= float64(len(vals))
	variance := 0.0
	for _, v := range vals {
		d := v - mean
		variance += d * d
	}
	variance /= float64(len(vals))
	return mean, math.Sqrt(variance)
}

func makeMask(nums []int) uint64 {
	var mask uint64
	for _, n := range nums {
		mask |= 1 << uint(n-1)
	}
	return mask
}

func intersectionCount(a, b uint64) int {
	count := 0
	for x := a & b; x != 0; x &= x - 1 {
		count++
	}
	return count
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func applyOverrideSet(dst map[int]bool, csv string) {
	if strings.TrimSpace(csv) == "" {
		return
	}
	for k := range dst {
		delete(dst, k)
	}
	for _, part := range strings.Split(csv, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		var n int
		if _, err := fmt.Sscanf(part, "%d", &n); err == nil && n >= 1 && n <= maxNumber {
			dst[n] = true
		}
	}
}

func tripleKeysFromNumbers(nums []int) []uint32 {
	keys := make([]uint32, 0, 20)
	for i := 0; i < ticketSize; i++ {
		for j := i + 1; j < ticketSize; j++ {
			for k := j + 1; k < ticketSize; k++ {
				keys = append(keys, tripleKey(nums[i], nums[j], nums[k]))
			}
		}
	}
	return keys
}

func keysOfSet(set map[int]bool) []int {
	keys := make([]int, 0, len(set))
	for n := range set {
		keys = append(keys, n)
	}
	sort.Ints(keys)
	return keys
}

func allNumbers() []int {
	nums := make([]int, 0, maxNumber)
	for n := 1; n <= maxNumber; n++ {
		nums = append(nums, n)
	}
	return nums
}

func weightedPickFromSet(rng *rand.Rand, candidates []int, selected map[int]bool, stats Stats, boost func(int) float64) int {
	total := 0.0
	weights := make([]float64, len(candidates))
	for i, n := range candidates {
		if selected[n] {
			continue
		}
		w := stats.WeightedMC[n]
		if w <= 0 {
			w = 1e-9
		}
		if boost != nil {
			w *= boost(n)
		}
		weights[i] = w
		total += w
	}
	if total == 0 {
		return 0
	}
	target := rng.Float64() * total
	running := 0.0
	for i, n := range candidates {
		if selected[n] || weights[i] == 0 {
			continue
		}
		running += weights[i]
		if running >= target {
			return n
		}
	}
	return 0
}

func candidatePairStarts(stats Stats, selected map[int]bool) []int {
	starts := make([]int, 0, 12)
	for start := 1; start < maxNumber; start++ {
		a, b := start, start+1
		if selected[a] && selected[b] {
			continue
		}
		carryCount := 0
		if stats.PreviousSet[a] && !selected[a] {
			carryCount++
		}
		if stats.PreviousSet[b] && !selected[b] {
			carryCount++
		}
		if carryCount > 0 {
			continue
		}
		starts = append(starts, start)
	}
	return starts
}

func countMembership(nums []int, set map[int]bool) int {
	count := 0
	for _, n := range nums {
		if set[n] {
			count++
		}
	}
	return count
}

func zoneIndex(n int) int {
	idx := (n - 1) / 9
	if idx > 4 {
		return 4
	}
	return idx
}

func isOdd(n int) bool {
	return n%2 == 1
}
