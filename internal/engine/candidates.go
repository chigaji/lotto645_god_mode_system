package engine

import "sync"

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
		if stats.Overdue[n] {
			t.OverdueCount++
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
	if carry != 1 || t.AC < 7 || t.AC > 10 {
		return nil
	}
	if !(t.Odd == 3 && t.Even == 3) && !(t.Odd == 4 && t.Even == 2) {
		return nil
	}
	if !(t.Low == 3 && t.High == 3) && !(t.Low == 4 && t.High == 2) {
		return nil
	}
	if t.ConsecPairs != 1 || t.Sum < 121 || t.Sum > 160 {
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
