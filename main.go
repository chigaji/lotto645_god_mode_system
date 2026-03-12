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
	maxNumber               = 45
	ticketSize              = 6
	defaultDrawNo           = 1214
	defaultMCTrials         = 1000000
	defaultMCCands          = 10000
	defaultCalibrationWins  = 12
	defaultCalibrationStep  = 3
	defaultCalibrationSamps = 500
	defaultCalibrationMC    = 500
	minCalibrationHistory   = 180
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
	DrawNo              int
	Workers             int
	MonteCarloTrials    int
	MonteCarloCandCap   int
	HTTPTimeout         time.Duration
	HotOverride         string
	ColdOverride        string
	CalibrationWindows  int
	CalibrationStride   int
	CalibrationSample   int
	CalibrationMCTrials int
	CalibrationBlend    float64
}

type StructuralProfile struct {
	Sum              int
	OddCount         int
	LowCount         int
	ZoneCounts       [5]int
	ConsecutivePairs int
	MaxDigitRepeat   int
}

type ModelWeights struct {
	Frequency  float64
	Decay      float64
	Markov     float64
	PairTriple float64
	Gap        float64
	Zone       float64
	MonteCarlo float64
}

type CalibrationResult struct {
	Prior            ModelWeights
	Learned          ModelWeights
	Final            ModelWeights
	WindowsEvaluated int
	Evidence         ModelWeights
}

type Stats struct {
	Draws        []Draw
	Latest       Draw
	PreviousSet  map[int]bool
	Frequency    [maxNumber + 1]float64
	Decay        [maxNumber + 1]float64
	GapScore     [maxNumber + 1]float64
	WeightedMC   [maxNumber + 1]float64
	PairScore    map[uint16]float64
	TripleScore  map[uint32]float64
	Transition   [maxNumber + 1][maxNumber + 1]float64
	Momentum     map[int]bool
	Hot          map[int]bool
	Cold         map[int]bool
	Profiles     []StructuralProfile
	ProfileDecay []float64
	ProfileCDF   []float64
	MarkovRef    []int
}

type DrawState struct {
	Chosen           [ticketSize]int
	Count            int
	Sum              int
	OddCount         int
	LowCount         int
	ZoneCounts       [5]int
	ConsecutivePairs int
	DigitCounts      [10]int
	MaxDigitRepeat   int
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

type rankedValue struct {
	Value float64
	Label float64
}

func main() {
	cfg := Config{}
	flag.IntVar(&cfg.DrawNo, "draw", defaultDrawNo, "target latest draw number")
	flag.IntVar(&cfg.Workers, "workers", runtime.NumCPU(), "worker count")
	flag.IntVar(&cfg.MonteCarloTrials, "mc-trials", defaultMCTrials, "monte carlo trial count")
	flag.IntVar(&cfg.MonteCarloCandCap, "mc-candidates", defaultMCCands, "max candidate tickets evaluated in monte carlo")
	flag.StringVar(&cfg.HotOverride, "hot", "12,34,38,27,1,13,33,45,18,16", "comma-separated hot numbers override")
	flag.StringVar(&cfg.ColdOverride, "cold", "43,2,5,8,44", "comma-separated cold numbers override")
	flag.IntVar(&cfg.CalibrationWindows, "calibration-windows", defaultCalibrationWins, "number of walk-forward windows")
	flag.IntVar(&cfg.CalibrationStride, "calibration-stride", defaultCalibrationStep, "draw stride between calibration windows")
	flag.IntVar(&cfg.CalibrationSample, "calibration-sample", defaultCalibrationSamps, "sampled candidate tickets per calibration window")
	flag.IntVar(&cfg.CalibrationMCTrials, "calibration-mc-trials", defaultCalibrationMC, "monte carlo trials per calibration window")
	flag.Float64Var(&cfg.CalibrationBlend, "calibration-blend", 0.35, "share of prior weights retained after calibration")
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

	calibration := calibrateWeights(draws, cfg)
	stats := buildStats(draws, cfg)
	candidates := generateCandidates(stats, cfg.Workers)
	if len(candidates) == 0 {
		panic("no tickets survived mandatory filters")
	}

	applyBaseScores(candidates, calibration.Final)
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].BaseScore > candidates[j].BaseScore
	})

	mcCap := minInt(cfg.MonteCarloCandCap, len(candidates))
	mcScores := monteCarloScores(candidates[:mcCap], stats, cfg.MonteCarloTrials, cfg.Workers)
	for i := 0; i < mcCap; i++ {
		candidates[i].MCScore = mcScores[i]
		candidates[i].FinalScore = weightedTicketScore(candidates[i], calibration.Final, true)
	}
	for i := mcCap; i < len(candidates); i++ {
		candidates[i].FinalScore = weightedTicketScore(candidates[i], calibration.Final, false)
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].FinalScore > candidates[j].FinalScore
	})

	printCalibration(calibration)
	labels := []string{"Line A", "Line B", "Line C", "Line D", "Line E"}
	for i := 0; i < minInt(5, len(candidates)); i++ {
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
		Draws:       draws,
		Latest:      draws[len(draws)-1],
		PairScore:   make(map[uint16]float64),
		TripleScore: make(map[uint32]float64),
		Momentum:    make(map[int]bool),
		Hot:         make(map[int]bool),
		Cold:        make(map[int]bool),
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

func generateCandidates(stats Stats, workers int) []Ticket {
	type combo struct{ a, b int }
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
								if ticket != nil {
									local = append(local, *ticket)
								}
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
	var diffs [maxNumber]bool
	diffCount := 0
	var lastDigits [10]int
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
			if !diffs[diff] {
				diffs[diff] = true
				diffCount++
			}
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

	t.AC = diffCount - 5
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
	return &t
}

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
		cold := weightedPickFromSet(rng, keysOfSet(stats.Cold), selected, stats, func(n int) float64 { return 2.2 })
		if cold == 0 {
			return nil
		}
		selected[cold] = true
		nums = append(nums, cold)
	}

	for countMembership(nums, stats.Hot) < 2 && len(nums) < ticketSize {
		hot := weightedPickFromSet(rng, keysOfSet(stats.Hot), selected, stats, func(n int) float64 { return 1.8 })
		if hot == 0 {
			break
		}
		selected[hot] = true
		nums = append(nums, hot)
	}

	for countMembership(nums, stats.Momentum) < 3 && len(nums) < ticketSize {
		m := weightedPickFromSet(rng, keysOfSet(stats.Momentum), selected, stats, func(n int) float64 { return 1.5 })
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
	var draw [ticketSize]int
	state := DrawState{}
	for pick := 0; pick < ticketSize; pick++ {
		var total float64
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
		var running float64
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
			prev := state.Chosen[i]
			a, b := prev, n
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

func buildMonteCarloIndex(candidates []Ticket) map[uint32][]int {
	index := make(map[uint32][]int, len(candidates)*8)
	for idx, ticket := range candidates {
		for _, key := range tripleKeysFromNumbers(ticket.Numbers[:]) {
			index[key] = append(index[key], idx)
		}
	}
	return index
}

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

func printCalibration(cal CalibrationResult) {
	fmt.Printf("Calibration Windows: %d\n", cal.WindowsEvaluated)
	fmt.Printf("Calibrated Weights: Freq %.3f Decay %.3f Markov %.3f PairTriple %.3f Gap %.3f Zone %.3f MC %.3f\n\n",
		cal.Final.Frequency,
		cal.Final.Decay,
		cal.Final.Markov,
		cal.Final.PairTriple,
		cal.Final.Gap,
		cal.Final.Zone,
		cal.Final.MonteCarlo,
	)
}

func printTicket(label string, t Ticket, stats Stats) {
	hot := make([]string, 0, 3)
	cold := make([]string, 0, 2)
	momentum := make([]string, 0, 4)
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
