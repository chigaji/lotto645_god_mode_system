package engine

import (
	"math"
	"sort"
)

func applyBaseScores(candidates []Ticket, weights ModelWeights) {
	for i := range candidates {
		candidates[i].BaseScore = weightedTicketScore(candidates[i], weights, false)
	}
}

func weightedTicketScore(t Ticket, weights ModelWeights, includeMC bool) float64 {
	if !includeMC {
		weights = withoutMonteCarlo(weights)
	}
	score := 0.0
	score += weights.Frequency * t.FreqScore
	score += weights.Decay * t.DecayScore
	score += weights.Markov * t.MarkovScore
	score += weights.PairTriple * ((t.PairScore + t.TripleScore) / 2)
	score += weights.Gap * t.GapScore
	score += weights.Zone * t.ZoneScore
	if includeMC {
		score += weights.MonteCarlo * normalizeProb(t.MCScore)
	}
	return 100 * score
}

func defaultModelWeights() ModelWeights {
	return ModelWeights{
		Frequency:  0.18,
		Decay:      0.12,
		Markov:     0.14,
		PairTriple: 0.16,
		Gap:        0.10,
		Zone:       0.10,
		MonteCarlo: 0.20,
	}
}

func withoutMonteCarlo(w ModelWeights) ModelWeights {
	sum := w.Frequency + w.Decay + w.Markov + w.PairTriple + w.Gap + w.Zone
	if sum == 0 {
		return defaultModelWeights()
	}
	return ModelWeights{
		Frequency:  w.Frequency / sum,
		Decay:      w.Decay / sum,
		Markov:     w.Markov / sum,
		PairTriple: w.PairTriple / sum,
		Gap:        w.Gap / sum,
		Zone:       w.Zone / sum,
	}
}

func normalizeWeights(evidence, fallback ModelWeights) ModelWeights {
	values := []float64{
		maxFloat(0, evidence.Frequency),
		maxFloat(0, evidence.Decay),
		maxFloat(0, evidence.Markov),
		maxFloat(0, evidence.PairTriple),
		maxFloat(0, evidence.Gap),
		maxFloat(0, evidence.Zone),
		maxFloat(0, evidence.MonteCarlo),
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	if sum == 0 {
		return fallback
	}
	return ModelWeights{
		Frequency:  values[0] / sum,
		Decay:      values[1] / sum,
		Markov:     values[2] / sum,
		PairTriple: values[3] / sum,
		Gap:        values[4] / sum,
		Zone:       values[5] / sum,
		MonteCarlo: values[6] / sum,
	}
}

func blendWeights(prior, learned ModelWeights, priorShare float64) ModelWeights {
	learnedShare := 1 - priorShare
	return normalizeWeights(ModelWeights{
		Frequency:  priorShare*prior.Frequency + learnedShare*learned.Frequency,
		Decay:      priorShare*prior.Decay + learnedShare*learned.Decay,
		Markov:     priorShare*prior.Markov + learnedShare*learned.Markov,
		PairTriple: priorShare*prior.PairTriple + learnedShare*learned.PairTriple,
		Gap:        priorShare*prior.Gap + learnedShare*learned.Gap,
		Zone:       priorShare*prior.Zone + learnedShare*learned.Zone,
		MonteCarlo: priorShare*prior.MonteCarlo + learnedShare*learned.MonteCarlo,
	}, prior)
}

func scaleWeights(w ModelWeights, scale float64) ModelWeights {
	return ModelWeights{
		Frequency:  w.Frequency * scale,
		Decay:      w.Decay * scale,
		Markov:     w.Markov * scale,
		PairTriple: w.PairTriple * scale,
		Gap:        w.Gap * scale,
		Zone:       w.Zone * scale,
		MonteCarlo: w.MonteCarlo * scale,
	}
}

func makeFeatureMatrix(sample []Ticket, mcScores []float64) [][]float64 {
	values := make([][]float64, 7)
	for i := range values {
		values[i] = make([]float64, len(sample))
	}
	for i, t := range sample {
		values[0][i] = t.FreqScore
		values[1][i] = t.DecayScore
		values[2][i] = t.MarkovScore
		values[3][i] = (t.PairScore + t.TripleScore) / 2
		values[4][i] = t.GapScore
		values[5][i] = t.ZoneScore
		values[6][i] = normalizeProb(mcScores[i])
	}
	return values
}

func featureLift(values, labels []float64) float64 {
	if len(values) == 0 || len(values) != len(labels) {
		return 0
	}
	pairs := make([]rankedValue, len(values))
	overall := 0.0
	for i := range values {
		pairs[i] = rankedValue{Value: values[i], Label: labels[i]}
		overall += labels[i]
	}
	overall /= float64(len(labels))
	sort.Slice(pairs, func(i, j int) bool {
		return pairs[i].Value > pairs[j].Value
	})
	k := maxInt(20, len(pairs)/10)
	if k > len(pairs) {
		k = len(pairs)
	}
	top := 0.0
	for i := 0; i < k; i++ {
		top += pairs[i].Label
	}
	top /= float64(k)
	if overall == 0 {
		return top
	}
	return maxFloat(0, (top/overall)-1)
}

func overlapUtility(matches int) float64 {
	switch matches {
	case 6:
		return 1.0
	case 5:
		return 0.7
	case 4:
		return 0.4
	case 3:
		return 0.2
	case 2:
		return 0.05
	default:
		return 0
	}
}

func averageNumberScore(nums [ticketSize]int, table []float64) float64 {
	sum := 0.0
	for _, n := range nums {
		sum += table[n]
	}
	return clamp01(sum / ticketSize / maxTableValue(table))
}

func maxTableValue(table []float64) float64 {
	max := 0.0
	for _, v := range table {
		if v > max {
			max = v
		}
	}
	if max == 0 {
		return 1
	}
	return max
}

func markovTicketScore(nums [ticketSize]int, stats Stats) float64 {
	sum := 0.0
	for _, n := range nums {
		p := 0.0
		for _, prev := range stats.MarkovRef {
			p += stats.Transition[prev][n]
		}
		sum += p / float64(len(stats.MarkovRef))
	}
	return clamp01(sum / ticketSize / 0.2)
}

func pairTicketScore(nums [ticketSize]int, scores map[uint16]float64) float64 {
	sum := 0.0
	cnt := 0.0
	for i := 0; i < ticketSize; i++ {
		for j := i + 1; j < ticketSize; j++ {
			sum += scores[pairKey(nums[i], nums[j])]
			cnt++
		}
	}
	if cnt == 0 {
		return 0
	}
	return clamp01(sum / cnt)
}

func tripleTicketScore(nums [ticketSize]int, scores map[uint32]float64) float64 {
	sum := 0.0
	cnt := 0.0
	for i := 0; i < ticketSize; i++ {
		for j := i + 1; j < ticketSize; j++ {
			for k := j + 1; k < ticketSize; k++ {
				sum += scores[tripleKey(nums[i], nums[j], nums[k])]
				cnt++
			}
		}
	}
	if cnt == 0 {
		return 0
	}
	return clamp01(sum / cnt)
}

func zoneBalanceScore(nums [ticketSize]int) float64 {
	zones := [5]int{}
	for _, n := range nums {
		zones[zoneIndex(n)]++
	}
	entropy := 0.0
	for _, c := range zones {
		if c == 0 {
			continue
		}
		p := float64(c) / ticketSize
		entropy -= p * math.Log(p)
	}
	return clamp01(entropy / math.Log(5))
}

func moderateGapScore(gap, mean, std float64) float64 {
	if std == 0 {
		return 0.5
	}
	target := mean + 0.5*std
	z := (gap - target) / std
	return math.Exp(-0.5 * z * z)
}

func normalizeProb(v float64) float64 {
	return clamp01(v * 20)
}
