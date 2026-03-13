package engine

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
	Overdue      map[int]bool
	Profiles     []StructuralProfile
	ProfileDecay []float64
	ProfileCDF   []float64
	MarkovRef    []int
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
	OverdueCount  int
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
