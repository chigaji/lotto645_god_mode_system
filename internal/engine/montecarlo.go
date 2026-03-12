package engine

import (
	"math"
	"math/rand"
	"sort"
	"sync"
	"time"
)

func monteCarloScores(candidates []Ticket, stats Stats, trials, workers int) []float64 {
	if len(candidates) == 0 || trials <= 0 {
		return make([]float64, len(candidates))
	}
	index := buildMonteCarloIndex(candidates)
	acc := make([]int, len(candidates))
	seed := time.Now().UnixNano()
	var mu sync.Mutex
	var wg sync.WaitGroup
	workers = maxInt(1, workers)
	drawsPerWorker := trials / workers
	remainder := trials % workers

	for w := 0; w < workers; w++ {
		localTrials := drawsPerWorker
		if w < remainder {
			localTrials++
		}
		wg.Add(1)
		go func(worker, n int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(seed + int64(worker)*7919))
			local := make([]int, len(candidates))
			seen := make([]int, len(candidates))
			stamp := 0
			for i := 0; i < n; i++ {
				draw := structuralDrawNumbers(rng, stats)
				stamp++
				for _, key := range tripleKeysFromNumbers(draw[:]) {
					for _, idx := range index[key] {
						if seen[idx] == stamp {
							continue
						}
						seen[idx] = stamp
						local[idx]++
					}
				}
			}
			mu.Lock()
			for i := range acc {
				acc[i] += local[i]
			}
			mu.Unlock()
		}(w, localTrials)
	}

	wg.Wait()
	scores := make([]float64, len(candidates))
	for i := range candidates {
		scores[i] = float64(acc[i]) / float64(trials)
	}
	return scores
}

func calibrationStructuralScores(candidates []Ticket, stats Stats) []float64 {
	scores := make([]float64, len(candidates))
	if len(stats.Draws) == 0 {
		return scores
	}
	start := maxInt(0, len(stats.Draws)-24)
	weights := stats.ProfileDecay[start:]
	total := 0.0
	for _, w := range weights {
		total += w
	}
	if total == 0 {
		total = float64(len(weights))
	}
	for i, ticket := range candidates {
		acc := 0.0
		for j := start; j < len(stats.Draws); j++ {
			w := stats.ProfileDecay[j]
			if w == 0 {
				w = 1
			}
			acc += w * overlapUtility(intersectionCount(ticket.Mask, stats.Draws[j].Mask))
		}
		scores[i] = acc / total
	}
	return scores
}

func structuralDrawNumbers(rng *rand.Rand, stats Stats) [ticketSize]int {
	for attempt := 0; attempt < 6; attempt++ {
		profile := sampleStructuralProfile(rng, stats)
		draw := sampleProfiledNumbers(rng, stats, profile)
		if profileDistance(draw, profile) <= 4.5 {
			return draw
		}
	}
	return sampleProfiledNumbers(rng, stats, sampleStructuralProfile(rng, stats))
}

func sampleStructuralProfile(rng *rand.Rand, stats Stats) StructuralProfile {
	if len(stats.ProfileCDF) == 0 {
		return StructuralProfile{}
	}
	target := rng.Float64() * stats.ProfileCDF[len(stats.ProfileCDF)-1]
	i := sort.Search(len(stats.ProfileCDF), func(i int) bool {
		return stats.ProfileCDF[i] >= target
	})
	if i < len(stats.Profiles) {
		return stats.Profiles[i]
	}
	return stats.Profiles[len(stats.Profiles)-1]
}

func sampleProfiledNumbers(rng *rand.Rand, stats Stats, profile StructuralProfile) [ticketSize]int {
	selected := [maxNumber + 1]bool{}
	state := DrawState{}
	var draw [ticketSize]int

	for pick := 0; pick < ticketSize; pick++ {
		total := 0.0
		weights := [maxNumber + 1]float64{}
		for n := 1; n <= maxNumber; n++ {
			if selected[n] {
				continue
			}
			w := structuralNumberWeight(n, state, selected, profile, stats)
			if w <= 0 {
				continue
			}
			weights[n] = w
			total += w
		}
		if total == 0 {
			for n := 1; n <= maxNumber; n++ {
				if !selected[n] {
					weights[n] = 1
					total++
				}
			}
		}
		target := rng.Float64() * total
		running := 0.0
		for n := 1; n <= maxNumber; n++ {
			if selected[n] || weights[n] == 0 {
				continue
			}
			running += weights[n]
			if running >= target {
				selected[n] = true
				draw[pick] = n
				addNumberToState(&state, n)
				break
			}
		}
	}

	sort.Ints(draw[:])
	return draw
}

func structuralNumberWeight(n int, state DrawState, selected [maxNumber + 1]bool, profile StructuralProfile, stats Stats) float64 {
	w := stats.WeightedMC[n]
	if w <= 0 {
		w = 1e-9
	}

	zone := zoneIndex(n)
	if profile.ZoneCounts[zone] > state.ZoneCounts[zone] {
		w *= 1.8
	} else {
		w *= 0.45
	}
	if isOdd(n) {
		if state.OddCount < profile.OddCount {
			w *= 1.3
		} else {
			w *= 0.75
		}
	} else if state.Count-state.OddCount < ticketSize-profile.OddCount {
		w *= 1.3
	} else {
		w *= 0.75
	}
	if n <= 22 {
		if state.LowCount < profile.LowCount {
			w *= 1.2
		} else {
			w *= 0.8
		}
	} else if state.Count-state.LowCount < ticketSize-profile.LowCount {
		w *= 1.2
	} else {
		w *= 0.8
	}

	if state.Count > 0 {
		pairAvg := 0.0
		for i := 0; i < state.Count; i++ {
			a, b := state.Chosen[i], n
			if a > b {
				a, b = b, a
			}
			pairAvg += stats.PairScore[pairKey(a, b)]
		}
		pairAvg /= float64(state.Count)
		w *= 0.85 + pairAvg
	}

	if state.Count > 1 {
		tripleAvg := 0.0
		tripleCnt := 0.0
		for i := 0; i < state.Count; i++ {
			for j := i + 1; j < state.Count; j++ {
				a, b, c := state.Chosen[i], state.Chosen[j], n
				if a > b {
					a, b = b, a
				}
				if b > c {
					b, c = c, b
				}
				if a > b {
					a, b = b, a
				}
				tripleAvg += stats.TripleScore[tripleKey(a, b, c)]
				tripleCnt++
			}
		}
		if tripleCnt > 0 {
			w *= 0.90 + tripleAvg/tripleCnt
		}
	}

	nextState := state
	addNumberToState(&nextState, n)
	if nextState.ConsecutivePairs > profile.ConsecutivePairs {
		w *= 0.25
	} else if nextState.ConsecutivePairs == profile.ConsecutivePairs {
		w *= 1.05
	}
	if nextState.MaxDigitRepeat > profile.MaxDigitRepeat+1 {
		w *= 0.2
	}

	remaining := ticketSize - nextState.Count
	minRemain, maxRemain := remainingSumBounds(selected, n, remaining)
	if profile.Sum < nextState.Sum+minRemain || profile.Sum > nextState.Sum+maxRemain {
		w *= 0.2
	} else {
		expected := nextState.Sum + (minRemain+maxRemain)/2
		closeness := 1 / (1 + math.Abs(float64(profile.Sum-expected))/18)
		w *= 0.9 + 0.7*closeness
	}

	return w
}

func buildMonteCarloIndex(candidates []Ticket) map[uint32][]int {
	index := make(map[uint32][]int, len(candidates)*8)
	for idx, ticket := range candidates {
		for _, key := range tripleKeysFromNumbers(ticket.Numbers[:]) {
			index[key] = append(index[key], idx)
		}
	}
	return index
}

func addNumberToState(state *DrawState, n int) {
	insertChosen(state, n)
	state.Count++
	state.Sum += n
	if isOdd(n) {
		state.OddCount++
	}
	if n <= 22 {
		state.LowCount++
	}
	state.ZoneCounts[zoneIndex(n)]++
	d := n % 10
	state.DigitCounts[d]++
	if state.DigitCounts[d] > state.MaxDigitRepeat {
		state.MaxDigitRepeat = state.DigitCounts[d]
	}
	if state.Count > 1 {
		idx := indexOfChosen(state, n)
		if idx > 0 && state.Chosen[idx]-state.Chosen[idx-1] == 1 {
			state.ConsecutivePairs++
		}
		if idx < state.Count-1 && state.Chosen[idx+1]-state.Chosen[idx] == 1 {
			state.ConsecutivePairs++
		}
		if idx > 0 && idx < state.Count-1 && state.Chosen[idx+1]-state.Chosen[idx-1] == 1 {
			state.ConsecutivePairs--
		}
	}
}

func insertChosen(state *DrawState, n int) {
	idx := 0
	for idx < state.Count && state.Chosen[idx] < n {
		idx++
	}
	for i := state.Count; i > idx; i-- {
		state.Chosen[i] = state.Chosen[i-1]
	}
	state.Chosen[idx] = n
}

func indexOfChosen(state *DrawState, n int) int {
	for i := 0; i < state.Count; i++ {
		if state.Chosen[i] == n {
			return i
		}
	}
	return -1
}

func remainingSumBounds(selected [maxNumber + 1]bool, added int, remaining int) (int, int) {
	if remaining <= 0 {
		return 0, 0
	}
	used := selected
	used[added] = true
	minSum := 0
	maxSum := 0
	count := 0
	for n := 1; n <= maxNumber && count < remaining; n++ {
		if !used[n] {
			minSum += n
			count++
		}
	}
	count = 0
	for n := maxNumber; n >= 1 && count < remaining; n-- {
		if !used[n] {
			maxSum += n
			count++
		}
	}
	return minSum, maxSum
}

func profileDistance(nums [ticketSize]int, profile StructuralProfile) float64 {
	actual := drawProfile(nums[:])
	dist := math.Abs(float64(actual.Sum-profile.Sum)) / 12
	dist += math.Abs(float64(actual.OddCount - profile.OddCount))
	dist += math.Abs(float64(actual.LowCount - profile.LowCount))
	dist += math.Abs(float64(actual.ConsecutivePairs - profile.ConsecutivePairs))
	dist += math.Abs(float64(actual.MaxDigitRepeat - profile.MaxDigitRepeat))
	for i := range actual.ZoneCounts {
		dist += 0.5 * math.Abs(float64(actual.ZoneCounts[i]-profile.ZoneCounts[i]))
	}
	return dist
}
