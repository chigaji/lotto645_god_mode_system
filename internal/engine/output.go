package engine

import (
	"fmt"
	"strings"
)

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
	overdue := make([]string, 0, 2)
	momentum := make([]string, 0, 4)
	for _, n := range t.Numbers {
		if stats.Hot[n] {
			hot = append(hot, fmt.Sprintf("%d", n))
		}
		if stats.Cold[n] {
			cold = append(cold, fmt.Sprintf("%d", n))
		}
		if stats.Overdue[n] {
			overdue = append(overdue, fmt.Sprintf("%d", n))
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
	fmt.Printf("Overdue: %s\n", strings.Join(overdue, ", "))
	fmt.Printf("Momentum: %s\n", strings.Join(momentum, ", "))
	fmt.Printf("Score: %.2f\n\n", t.FinalScore)
}
