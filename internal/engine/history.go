package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
)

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
