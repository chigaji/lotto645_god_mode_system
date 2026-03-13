package engine

import (
	"flag"
	"runtime"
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

type Config struct {
	DrawNo              int
	Workers             int
	MonteCarloTrials    int
	MonteCarloCandCap   int
	HTTPTimeout         time.Duration
	HotOverride         string
	ColdOverride        string
	OverdueOverride     string
	CalibrationWindows  int
	CalibrationStride   int
	CalibrationSample   int
	CalibrationMCTrials int
	CalibrationBlend    float64
}

func ParseConfig() Config {
	cfg := Config{}
	flag.IntVar(&cfg.DrawNo, "draw", defaultDrawNo, "target latest draw number")
	flag.IntVar(&cfg.Workers, "workers", runtime.NumCPU(), "worker count")
	flag.IntVar(&cfg.MonteCarloTrials, "mc-trials", defaultMCTrials, "monte carlo trial count")
	flag.IntVar(&cfg.MonteCarloCandCap, "mc-candidates", defaultMCCands, "max candidate tickets evaluated in monte carlo")
	flag.StringVar(&cfg.HotOverride, "hot", "", "comma-separated hot numbers override")
	flag.StringVar(&cfg.ColdOverride, "cold", "", "comma-separated cold numbers override")
	flag.StringVar(&cfg.OverdueOverride, "overdue", "", "comma-separated overdue numbers override")
	flag.IntVar(&cfg.CalibrationWindows, "calibration-windows", defaultCalibrationWins, "number of walk-forward windows")
	flag.IntVar(&cfg.CalibrationStride, "calibration-stride", defaultCalibrationStep, "draw stride between calibration windows")
	flag.IntVar(&cfg.CalibrationSample, "calibration-sample", defaultCalibrationSamps, "sampled candidate tickets per calibration window")
	flag.IntVar(&cfg.CalibrationMCTrials, "calibration-mc-trials", defaultCalibrationMC, "monte carlo trials per calibration window")
	flag.Float64Var(&cfg.CalibrationBlend, "calibration-blend", 0.35, "share of prior weights retained after calibration")
	timeout := flag.Duration("http-timeout", 15*time.Second, "http timeout")
	flag.Parse()
	cfg.HTTPTimeout = *timeout
	return cfg
}
