package engine

import (
	"math/rand"
	"sort"
	"sync"
)

func calibrateWeights(draws []Draw, cfg Config) CalibrationResult {
	prior := defaultModelWeights()
	if cfg.CalibrationWindows <= 0 || cfg.CalibrationSample <= 0 || len(draws) <= minCalibrationHistory {
		return CalibrationResult{Prior: prior, Learned: prior, Final: prior}
	}

	start := maxInt(minCalibrationHistory, len(draws)-cfg.CalibrationWindows*maxInt(1, cfg.CalibrationStride))
	windowIdxs := make([]int, 0, cfg.CalibrationWindows)
	for targetIdx := start; targetIdx < len(draws); targetIdx += maxInt(1, cfg.CalibrationStride) {
		windowIdxs = append(windowIdxs, targetIdx)
	}

	type calibrationChunk struct {
		evidence ModelWeights
		ok       bool
	}

	jobs := make(chan int, len(windowIdxs))
	results := make(chan calibrationChunk, len(windowIdxs))
	windowWorkers := maxInt(1, minInt(cfg.Workers, 4))
	var wg sync.WaitGroup
	for w := 0; w < windowWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for targetIdx := range jobs {
				history := draws[:targetIdx]
				target := draws[targetIdx]
				historyCfg := cfg
				historyCfg.HotOverride = ""
				historyCfg.ColdOverride = ""
				historyCfg.OverdueOverride = ""
				stats := buildStats(history, historyCfg)
				sample := sampleFilteredTickets(stats, cfg.CalibrationSample, int64(target.No)*104729)
				if len(sample) < 100 {
					results <- calibrationChunk{}
					continue
				}

				mcScores := calibrationStructuralScores(sample, stats)
				valueSets := makeFeatureMatrix(sample, mcScores)
				labels := make([]float64, len(sample))
				for i := range sample {
					labels[i] = overlapUtility(intersectionCount(sample[i].Mask, target.Mask))
				}

				results <- calibrationChunk{
					ok: true,
					evidence: ModelWeights{
						Frequency:  featureLift(valueSets[0], labels),
						Decay:      featureLift(valueSets[1], labels),
						Markov:     featureLift(valueSets[2], labels),
						PairTriple: featureLift(valueSets[3], labels),
						Gap:        featureLift(valueSets[4], labels),
						Zone:       featureLift(valueSets[5], labels),
						MonteCarlo: featureLift(valueSets[6], labels),
					},
				}
			}
		}()
	}

	for _, idx := range windowIdxs {
		jobs <- idx
	}
	close(jobs)
	go func() {
		wg.Wait()
		close(results)
	}()

	evidence := ModelWeights{}
	windows := 0
	for result := range results {
		if !result.ok {
			continue
		}
		evidence.Frequency += result.evidence.Frequency
		evidence.Decay += result.evidence.Decay
		evidence.Markov += result.evidence.Markov
		evidence.PairTriple += result.evidence.PairTriple
		evidence.Gap += result.evidence.Gap
		evidence.Zone += result.evidence.Zone
		evidence.MonteCarlo += result.evidence.MonteCarlo
		windows++
	}
	if windows == 0 {
		return CalibrationResult{Prior: prior, Learned: prior, Final: prior}
	}

	evidence = scaleWeights(evidence, 1/float64(windows))
	learned := normalizeWeights(evidence, prior)
	final := blendWeights(prior, learned, clamp01(cfg.CalibrationBlend))

	return CalibrationResult{
		Prior:            prior,
		Learned:          learned,
		Final:            final,
		WindowsEvaluated: windows,
		Evidence:         evidence,
	}
}

func sampleFilteredTickets(stats Stats, sampleSize int, seed int64) []Ticket {
	rng := rand.New(rand.NewSource(seed))
	tickets := make([]Ticket, 0, sampleSize)
	seen := make(map[uint64]bool, sampleSize)
	attemptLimit := sampleSize * 200
	for attempts := 0; attempts < attemptLimit && len(tickets) < sampleSize; attempts++ {
		ticket := buildConstrainedTicket(rng, stats)
		if ticket == nil || seen[ticket.Mask] {
			continue
		}
		seen[ticket.Mask] = true
		tickets = append(tickets, *ticket)
	}
	return tickets
}

func buildConstrainedTicket(rng *rand.Rand, stats Stats) *Ticket {
	selected := make(map[int]bool, ticketSize)
	nums := make([]int, 0, ticketSize)

	carry := weightedPickFromSet(rng, keysOfSet(stats.PreviousSet), selected, stats, nil)
	if carry == 0 {
		return nil
	}
	selected[carry] = true
	nums = append(nums, carry)

	pairOptions := candidatePairStarts(stats, selected)
	if len(pairOptions) == 0 {
		return nil
	}
	start := pairOptions[rng.Intn(len(pairOptions))]
	for _, n := range []int{start, start + 1} {
		if !selected[n] {
			selected[n] = true
			nums = append(nums, n)
		}
	}

	if countMembership(nums, stats.Cold) < 1 {
		cold := weightedPickFromSet(rng, keysOfSet(stats.Cold), selected, stats, func(int) float64 { return 2.2 })
		if cold == 0 {
			return nil
		}
		selected[cold] = true
		nums = append(nums, cold)
	}
	for countMembership(nums, stats.Hot) < 2 && len(nums) < ticketSize {
		hot := weightedPickFromSet(rng, keysOfSet(stats.Hot), selected, stats, func(int) float64 { return 1.8 })
		if hot == 0 {
			break
		}
		selected[hot] = true
		nums = append(nums, hot)
	}
	for countMembership(nums, stats.Momentum) < 3 && len(nums) < ticketSize {
		m := weightedPickFromSet(rng, keysOfSet(stats.Momentum), selected, stats, func(int) float64 { return 1.5 })
		if m == 0 {
			break
		}
		selected[m] = true
		nums = append(nums, m)
	}

	all := allNumbers()
	for len(nums) < ticketSize {
		n := weightedPickFromSet(rng, all, selected, stats, nil)
		if n == 0 {
			return nil
		}
		selected[n] = true
		nums = append(nums, n)
	}

	var arr [ticketSize]int
	copy(arr[:], nums)
	sort.Ints(arr[:])
	return evaluateTicket(arr, stats)
}
