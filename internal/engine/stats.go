package engine

import "sort"

func buildStats(draws []Draw, cfg Config) Stats {
	stats := Stats{
		Draws:       draws,
		Latest:      draws[len(draws)-1],
		PairScore:   make(map[uint16]float64),
		TripleScore: make(map[uint32]float64),
		Momentum:    make(map[int]bool),
		Hot:         make(map[int]bool),
		Cold:        make(map[int]bool),
		Overdue:     make(map[int]bool),
		MarkovRef:   append([]int(nil), draws[len(draws)-1].Sorted...),
	}
	stats.PreviousSet = make(map[int]bool, ticketSize)
	for _, n := range stats.Latest.Sorted {
		stats.PreviousSet[n] = true
	}

	total := float64(len(draws))
	lastSeen := make([]int, maxNumber+1)
	for i := range lastSeen {
		lastSeen[i] = -1
	}
	start15Year := draws[0].No
	if stats.Latest.No > 780 {
		start15Year = stats.Latest.No - 779
	}
	hotCounts := make([]int, maxNumber+1)
	gaps := make([]float64, maxNumber+1)

	for idx, draw := range draws {
		w := float64(idx+1) / total
		stats.Profiles = append(stats.Profiles, drawProfile(draw.Sorted))
		stats.ProfileDecay = append(stats.ProfileDecay, w)
		for _, n := range draw.Sorted {
			stats.Frequency[n]++
			stats.Decay[n] += w
			lastSeen[n] = idx
			if draw.No >= start15Year {
				hotCounts[n]++
			}
		}
		for i := 0; i < ticketSize; i++ {
			for j := i + 1; j < ticketSize; j++ {
				stats.PairScore[pairKey(draw.Sorted[i], draw.Sorted[j])]++
			}
		}
		for i := 0; i < ticketSize; i++ {
			for j := i + 1; j < ticketSize; j++ {
				for k := j + 1; k < ticketSize; k++ {
					stats.TripleScore[tripleKey(draw.Sorted[i], draw.Sorted[j], draw.Sorted[k])]++
				}
			}
		}
		if idx > 0 {
			prev := draws[idx-1].Sorted
			for _, a := range prev {
				for _, b := range draw.Sorted {
					stats.Transition[a][b]++
				}
			}
		}
	}

	for n := 1; n <= maxNumber; n++ {
		if lastSeen[n] == -1 {
			gaps[n] = total
		} else {
			gaps[n] = total - float64(lastSeen[n]) - 1
		}
	}
	gMean, gStd := meanStd(gaps[1:])
	for n := 1; n <= maxNumber; n++ {
		stats.Frequency[n] /= total
		stats.Decay[n] /= total
		stats.GapScore[n] = moderateGapScore(gaps[n], gMean, gStd)
	}

	normalizeMap(stats.PairScore)
	normalizeMap(stats.TripleScore)
	for a := 1; a <= maxNumber; a++ {
		rowSum := 0.0
		for b := 1; b <= maxNumber; b++ {
			rowSum += stats.Transition[a][b]
		}
		if rowSum == 0 {
			continue
		}
		for b := 1; b <= maxNumber; b++ {
			stats.Transition[a][b] /= rowSum
		}
	}

	for _, draw := range draws[maxInt(0, len(draws)-10):] {
		for _, n := range draw.Sorted {
			stats.Momentum[n] = true
		}
	}

	type numberedCount struct {
		Number int
		Count  int
	}

	var hotRank []numberedCount
	for n := 1; n <= maxNumber; n++ {
		hotRank = append(hotRank, numberedCount{Number: n, Count: hotCounts[n]})
	}
	sort.Slice(hotRank, func(i, j int) bool {
		if hotRank[i].Count == hotRank[j].Count {
			return hotRank[i].Number < hotRank[j].Number
		}
		return hotRank[i].Count > hotRank[j].Count
	})
	for i := 0; i < minInt(10, len(hotRank)); i++ {
		stats.Hot[hotRank[i].Number] = true
	}

	var coldRank []numberedCount
	var overdueRank []numberedCount
	for n := 1; n <= maxNumber; n++ {
		coldRank = append(coldRank, numberedCount{Number: n, Count: hotCounts[n]})
		overdueRank = append(overdueRank, numberedCount{Number: n, Count: int(gaps[n] * 1000)})
	}
	sort.Slice(coldRank, func(i, j int) bool {
		if coldRank[i].Count == coldRank[j].Count {
			return coldRank[i].Number < coldRank[j].Number
		}
		return coldRank[i].Count < coldRank[j].Count
	})
	for i := 0; i < minInt(5, len(coldRank)); i++ {
		stats.Cold[coldRank[i].Number] = true
	}
	sort.Slice(overdueRank, func(i, j int) bool {
		if overdueRank[i].Count == overdueRank[j].Count {
			return overdueRank[i].Number < overdueRank[j].Number
		}
		return overdueRank[i].Count > overdueRank[j].Count
	})
	for i := 0; i < minInt(5, len(overdueRank)); i++ {
		stats.Overdue[overdueRank[i].Number] = true
	}

	applyOverrideSet(stats.Hot, cfg.HotOverride)
	applyOverrideSet(stats.Cold, cfg.ColdOverride)
	applyOverrideSet(stats.Overdue, cfg.OverdueOverride)

	markovBase := make([]float64, maxNumber+1)
	for n := 1; n <= maxNumber; n++ {
		s := 0.0
		for _, prev := range stats.MarkovRef {
			s += stats.Transition[prev][n]
		}
		markovBase[n] = s / float64(len(stats.MarkovRef))
	}
	for n := 1; n <= maxNumber; n++ {
		stats.WeightedMC[n] = 0.35*stats.Frequency[n] + 0.20*stats.Decay[n] + 0.15*markovBase[n] + 0.15*stats.GapScore[n]
		if stats.WeightedMC[n] <= 0 {
			stats.WeightedMC[n] = 1e-9
		}
	}

	stats.ProfileCDF = make([]float64, len(stats.ProfileDecay))
	running := 0.0
	for i, w := range stats.ProfileDecay {
		running += w
		stats.ProfileCDF[i] = running
	}

	return stats
}
