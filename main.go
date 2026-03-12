package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxNumber         = 45
	ticketSize        = 6
	totalCombinations = 8145060
	defaultDrawNo     = 1214
	defaultMCTrials   = 1000000
	defaultMCCands    = 50000
)

type Draw struct {
	No     int
	Date   string
	Main   [ticketSize]int
	Bonus  int
	Mask   uint64
	Sorted []int
}

type apiDraw struct {
	DrawNo  int    `json:"draw_no"`
	Numbers []int  `json:"numbers"`
	Bonus   int    `json:"bonus_no"`
	Date    string `json:"date"`
}

type Config struct {
	DrawNo            int
	Workers           int
	MonteCarloTrials  int
	MonteCarloCandCap int
	HTTPTimeout       time.Duration
	HotOverride       string
	ColdOverride      string
}

type Stats struct {
	Draws             []Draw
	Latest            Draw
	PreviousSet       map[int]bool
	Frequency         [maxNumber + 1]float64
	Decay             [maxNumber + 1]float64
	GapScore          [maxNumber + 1]float64
	WeightedMC        [maxNumber + 1]float64
	PairScore         map[uint16]float64
	TripleScore       map[uint32]float64
	Transition        [maxNumber + 1][maxNumber + 1]float64
	Momentum          map[int]bool
	Hot               map[int]bool
	Cold              map[int]bool
	PrevDrawNumbers   []int
	MarkovReference   []int
	HistoryWindowDraw int
}

type Ticket struct {
	Numbers       [ticketSize]int
	Mask          uint64
	Sum           int
	AC            int
	Odd           int
	Even          int
	Low           int
	High          int
	HotCount      int
	ColdCount     int
	MomentumCount int
	ConsecPairs   int
	FreqScore     float64
	DecayScore    float64
	MarkovScore   float64
	PairScore     float64
	TripleScore   float64
	GapScore      float64
	ZoneScore     float64
	MCScore       float64
	BaseScore     float64
	FinalScore    float64
}

func main() {
	cfg := Config{}
	flag.IntVar(&cfg.DrawNo, "draw", defaultDrawNo, "target latest draw number")
	flag.IntVar(&cfg.Workers, "workers", runtime.NumCPU(), "worker count")
	flag.IntVar(&cfg.MonteCarloTrials, "mc-trials", defaultMCTrials, "monte carlo trial count")
	flag.IntVar(&cfg.MonteCarloCandCap, "mc-candidates", defaultMCCands, "max candidate tickets evaluated in monte carlo")
	flag.StringVar(&cfg.HotOverride, "hot", "12,34,38,27,1,13,33,45,18,16", "comma-separated hot numbers override")
	flag.StringVar(&cfg.ColdOverride, "cold", "43,2,5,8,44", "comma-separated cold numbers override")
	timeout := flag.Duration("http-timeout", 15*time.Second, "http timeout")
	flag.Parse()
	cfg.HTTPTimeout = *timeout

	ctx := context.Background()
	draws, err := fetchHistory(ctx, cfg)
	if err != nil {
		panic(err)
	}
	if len(draws) == 0 {
		panic("no draw history fetched")
	}

	stats := buildStats(draws, cfg)
	candidates := generateCandidates(stats, cfg.Workers)
	if len(candidates) == 0 {
		panic("no tickets survived mandatory filters")
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].BaseScore > candidates[j].BaseScore
	})
	mcCap := minInt(cfg.MonteCarloCandCap, len(candidates))
	evaluateMonteCarlo(candidates[:mcCap], stats, cfg)
	for i := range candidates[mcCap:] {
		candidates[mcCap+i].FinalScore = weightedFinalScore(candidates[mcCap+i], false)
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].FinalScore > candidates[j].FinalScore
	})

	labels := []string{"Line A", "Line B", "Line C", "Line D", "Line E"}
	limit := minInt(5, len(candidates))
	for i := 0; i < limit; i++ {
		printTicket(labels[i], candidates[i], stats)
	}
}

func fetchHistory(ctx context.Context, cfg Config) ([]Draw, error) {
	client := &http.Client{Timeout: cfg.HTTPTimeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://smok95.github.io/lotto/results/all.json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var apiDraws []apiDraw
	if err := json.NewDecoder(resp.Body).Decode(&apiDraws); err != nil {
		return nil, err
	}

	draws := make([]Draw, 0, minInt(cfg.DrawNo, len(apiDraws)))
	for _, api := range apiDraws {
		if api.DrawNo > cfg.DrawNo || len(api.Numbers) != ticketSize {
			continue
		}
		main := [ticketSize]int{api.Numbers[0], api.Numbers[1], api.Numbers[2], api.Numbers[3], api.Numbers[4], api.Numbers[5]}
		sorted := append([]int(nil), api.Numbers...)
		sort.Ints(sorted)
		draws = append(draws, Draw{
			No:     api.DrawNo,
			Date:   api.Date,
			Main:   main,
			Bonus:  api.Bonus,
			Mask:   makeMask(sorted),
			Sorted: sorted,
		})
	}
	return draws, nil
}

func buildStats(draws []Draw, cfg Config) Stats {
	stats := Stats{
		Draws:           draws,
		Latest:          draws[len(draws)-1],
		PairScore:       make(map[uint16]float64),
		TripleScore:     make(map[uint32]float64),
		Momentum:        make(map[int]bool),
		Hot:             make(map[int]bool),
		Cold:            make(map[int]bool),
		PrevDrawNumbers: append([]int(nil), draws[len(draws)-1].Sorted...),
		MarkovReference: append([]int(nil), draws[len(draws)-1].Sorted...),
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
		var rowSum float64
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
	for n := 1; n <= maxNumber; n++ {
		coldRank = append(coldRank, numberedCount{Number: n, Count: int(gaps[n] * 1000)})
	}
	sort.Slice(coldRank, func(i, j int) bool {
		if coldRank[i].Count == coldRank[j].Count {
			return coldRank[i].Number < coldRank[j].Number
		}
		return coldRank[i].Count > coldRank[j].Count
	})
	for i := 0; i < minInt(5, len(coldRank)); i++ {
		stats.Cold[coldRank[i].Number] = true
	}

	applyOverrideSet(stats.Hot, cfg.HotOverride)
	applyOverrideSet(stats.Cold, cfg.ColdOverride)

	markovBase := make([]float64, maxNumber+1)
	for n := 1; n <= maxNumber; n++ {
		var s float64
		for _, prev := range stats.MarkovReference {
			s += stats.Transition[prev][n]
		}
		markovBase[n] = s / float64(len(stats.MarkovReference))
	}
	for n := 1; n <= maxNumber; n++ {
		stats.WeightedMC[n] = 0.45*stats.Frequency[n] + 0.35*stats.Decay[n] + 0.20*markovBase[n]
		if stats.WeightedMC[n] <= 0 {
			stats.WeightedMC[n] = 1e-9
		}
	}

	return stats
}

func generateCandidates(stats Stats, workers int) []Ticket {
	type combo struct {
		a int
		b int
	}
	jobs := make(chan combo, 1024)
	results := make(chan []Ticket, workers)
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := make([]Ticket, 0, 8192)
			for job := range jobs {
				for c := job.b + 1; c <= maxNumber-3; c++ {
					for d := c + 1; d <= maxNumber-2; d++ {
						for e := d + 1; e <= maxNumber-1; e++ {
							for f := e + 1; f <= maxNumber; f++ {
								ticket := evaluateTicket([ticketSize]int{job.a, job.b, c, d, e, f}, stats)
								if ticket == nil {
									continue
								}
								local = append(local, *ticket)
							}
						}
					}
				}
			}
			results <- local
		}()
	}

	go func() {
		for a := 1; a <= maxNumber-5; a++ {
			for b := a + 1; b <= maxNumber-4; b++ {
				jobs <- combo{a: a, b: b}
			}
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()

	all := make([]Ticket, 0, 32768)
	for batch := range results {
		all = append(all, batch...)
	}
	return all
}

func evaluateTicket(nums [ticketSize]int, stats Stats) *Ticket {
	t := Ticket{Numbers: nums, Mask: makeMask(nums[:])}
	diffs := make(map[int]struct{}, 15)
	lastDigits := make(map[int]int, 6)
	carry := 0
	for i, n := range nums {
		t.Sum += n
		if n%2 == 0 {
			t.Even++
		} else {
			t.Odd++
		}
		if n <= 22 {
			t.Low++
		} else {
			t.High++
		}
		if stats.Hot[n] {
			t.HotCount++
		}
		if stats.Cold[n] {
			t.ColdCount++
		}
		if stats.Momentum[n] {
			t.MomentumCount++
		}
		if stats.PreviousSet[n] {
			carry++
		}
		lastDigits[n%10]++
		for j := i + 1; j < ticketSize; j++ {
			diff := nums[j] - n
			diffs[diff] = struct{}{}
			if diff == 1 {
				t.ConsecPairs++
			}
		}
	}
	for _, c := range lastDigits {
		if c > 2 {
			return nil
		}
	}

	t.AC = len(diffs) - 5
	if carry != 1 {
		return nil
	}
	if t.AC < 7 || t.AC > 10 {
		return nil
	}
	if !(t.Odd == 3 && t.Even == 3) && !(t.Odd == 4 && t.Even == 2) {
		return nil
	}
	if !(t.Low == 3 && t.High == 3) && !(t.Low == 4 && t.High == 2) {
		return nil
	}
	if t.ConsecPairs != 1 {
		return nil
	}
	if t.Sum < 121 || t.Sum > 160 {
		return nil
	}
	if t.HotCount < 2 || t.ColdCount < 1 || t.MomentumCount < 3 {
		return nil
	}

	t.FreqScore = averageNumberScore(nums, stats.Frequency[:])
	t.DecayScore = averageNumberScore(nums, stats.Decay[:])
	t.MarkovScore = markovTicketScore(nums, stats)
	t.PairScore = pairTicketScore(nums, stats.PairScore)
	t.TripleScore = tripleTicketScore(nums, stats.TripleScore)
	t.GapScore = averageNumberScore(nums, stats.GapScore[:])
	t.ZoneScore = zoneBalanceScore(nums)
	t.BaseScore = weightedBaseScore(t)
	return &t
}

func evaluateMonteCarlo(candidates []Ticket, stats Stats, cfg Config) {
	index := buildMonteCarloIndex(candidates)
	seed := time.Now().UnixNano()
	workers := cfg.Workers
	drawsPerWorker := cfg.MonteCarloTrials / workers
	remainder := cfg.MonteCarloTrials % workers
	acc := make([]int, len(candidates))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		trials := drawsPerWorker
		if w < remainder {
			trials++
		}
		wg.Add(1)
		go func(worker int, n int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(seed + int64(worker)*7919))
			local := make([]int, len(candidates))
			seen := make([]int, len(candidates))
			stamp := 0
			for i := 0; i < n; i++ {
				draw := weightedDrawNumbers(rng, stats.WeightedMC[:])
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
		}(w, trials)
	}
	wg.Wait()
	for i := range candidates {
		candidates[i].MCScore = float64(acc[i]) / float64(cfg.MonteCarloTrials)
		candidates[i].FinalScore = weightedFinalScore(candidates[i], true)
	}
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

func weightedDrawNumbers(rng *rand.Rand, weights []float64) [ticketSize]int {
	selected := make([]bool, maxNumber+1)
	var draw [ticketSize]int
	for pick := 0; pick < ticketSize; pick++ {
		var total float64
		for n := 1; n <= maxNumber; n++ {
			if !selected[n] {
				total += weights[n]
			}
		}
		target := rng.Float64() * total
		var running float64
		for n := 1; n <= maxNumber; n++ {
			if selected[n] {
				continue
			}
			running += weights[n]
			if running >= target {
				selected[n] = true
				draw[pick] = n
				break
			}
		}
	}
	sort.Ints(draw[:])
	return draw
}

func weightedBaseScore(t Ticket) float64 {
	return 100 * (0.25*t.FreqScore + 0.15*t.MarkovScore + 0.15*((t.PairScore+t.TripleScore)/2) + 0.10*t.GapScore + 0.10*t.ZoneScore + 0.25*t.DecayScore)
}

func weightedFinalScore(t Ticket, includeMC bool) float64 {
	mc := 0.0
	if includeMC {
		mc = normalizeProb(t.MCScore)
	}
	return 100 * (0.25*t.FreqScore + 0.15*t.MarkovScore + 0.15*((t.PairScore+t.TripleScore)/2) + 0.10*t.GapScore + 0.10*t.ZoneScore + 0.25*mc)
}

func normalizeProb(v float64) float64 {
	return math.Min(1, v*20)
}

func averageNumberScore(nums [ticketSize]int, table []float64) float64 {
	var sum float64
	for _, n := range nums {
		sum += table[n]
	}
	return clamp01(sum / ticketSize / maxTableValue(table))
}

func maxTableValue(table []float64) float64 {
	var max float64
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
	var sum float64
	for _, n := range nums {
		var p float64
		for _, prev := range stats.MarkovReference {
			p += stats.Transition[prev][n]
		}
		sum += p / float64(len(stats.MarkovReference))
	}
	return clamp01(sum / ticketSize / 0.2)
}

func pairTicketScore(nums [ticketSize]int, scores map[uint16]float64) float64 {
	var sum float64
	var cnt float64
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
	var sum float64
	var cnt float64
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
		idx := (n - 1) / 9
		if idx > 4 {
			idx = 4
		}
		zones[idx]++
	}
	var entropy float64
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

func pairKey(a, b int) uint16 {
	return uint16(a<<8 | b)
}

func tripleKey(a, b, c int) uint32 {
	return uint32(a<<16 | b<<8 | c)
}

func normalizeMap[T comparable](m map[T]float64) {
	var max float64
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
	var mean float64
	for _, v := range vals {
		mean += v
	}
	mean /= float64(len(vals))
	var variance float64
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

func printTicket(label string, t Ticket, stats Stats) {
	hot := make([]string, 0, 2)
	cold := make([]string, 0, 1)
	momentum := make([]string, 0, 3)
	for _, n := range t.Numbers {
		if stats.Hot[n] {
			hot = append(hot, fmt.Sprintf("%d", n))
		}
		if stats.Cold[n] {
			cold = append(cold, fmt.Sprintf("%d", n))
		}
		if stats.Momentum[n] {
			momentum = append(momentum, fmt.Sprintf("%d", n))
		}
	}
	fmt.Println(label)
	fmt.Printf("Numbers: %d %d %d %d %d %d\n", t.Numbers[0], t.Numbers[1], t.Numbers[2], t.Numbers[3], t.Numbers[4], t.Numbers[5])
	fmt.Printf("Sum: %d\n", t.Sum)
	fmt.Printf("AC: %d\n", t.AC)
	fmt.Printf("Odd/Even: %d/%d\n", t.Odd, t.Even)
	fmt.Printf("High/Low: %d/%d\n", t.High, t.Low)
	fmt.Printf("Hot: %s\n", strings.Join(hot, ", "))
	fmt.Printf("Cold: %s\n", strings.Join(cold, ", "))
	fmt.Printf("Momentum: %s\n", strings.Join(momentum, ", "))
	fmt.Printf("Score: %.2f\n\n", t.FinalScore)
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
