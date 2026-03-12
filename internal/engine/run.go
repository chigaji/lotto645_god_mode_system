package engine

import (
	"context"
	"errors"
	"sort"
)

func Run(ctx context.Context, cfg Config) error {
	draws, err := fetchHistory(ctx, cfg)
	if err != nil {
		return err
	}
	if len(draws) == 0 {
		return errors.New("no draw history fetched")
	}

	calibration := calibrateWeights(draws, cfg)
	stats := buildStats(draws, cfg)
	candidates := generateCandidates(stats, cfg.Workers)
	if len(candidates) == 0 {
		return errors.New("no tickets survived mandatory filters")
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
	return nil
}
