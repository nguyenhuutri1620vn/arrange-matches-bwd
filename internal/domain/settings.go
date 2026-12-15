package domain

const (
	MinCourts = 1
	MaxCourts = 3
	// MaxGroupSize caps players who came together. Four fill a court, so
	// a group of five plays together four at a time (host, 2026-11-17).
	MaxGroupSize = 5
)

// MatchRules are the tunable thresholds of the matchmaking rules.
type MatchRules struct {
	// GenderGapThreshold: in a 3-1 lineup, the average level of the three
	// must exceed the level of the odd one by at least this much.
	GenderGapThreshold int
	// BalanceThreshold: max allowed difference of team level sums.
	BalanceThreshold int
	// RepeatLookback: how many of a player's latest matches count when
	// avoiding repeated teammates and opponents.
	RepeatLookback int
}

// RatingRules tune the level suggestion shown after a scored match.
type RatingRules struct {
	// PointsPerLevel: expected winning margin, in a 21-point game, for each
	// point of team level difference.
	PointsPerLevel int
	// SuggestMargin: how far the real margin must be from the expected one
	// before a level change is suggested.
	SuggestMargin int
}

// Settings are the app-wide defaults; fees prefill a new session.
type Settings struct {
	FeeMale   int64
	FeeFemale int64
	CourtFee  int64
	Rules     MatchRules
	Rating    RatingRules
}

// DefaultSettings is the single source of the default fees and thresholds.
func DefaultSettings() Settings {
	return Settings{
		FeeMale:   70000,
		FeeFemale: 60000,
		CourtFee:  0,
		Rules: MatchRules{
			GenderGapThreshold: 2,
			BalanceThreshold:   2,
			RepeatLookback:     3,
		},
		Rating: RatingRules{PointsPerLevel: 2, SuggestMargin: 8},
	}
}

func (s Settings) Validate() error {
	if s.FeeMale < 0 || s.FeeFemale < 0 || s.CourtFee < 0 {
		return ErrInvalidAmount
	}
	r := s.Rules
	if r.GenderGapThreshold < 0 || r.BalanceThreshold < 0 || r.RepeatLookback < 0 {
		return ErrInvalidInput
	}
	if s.Rating.PointsPerLevel < 0 || s.Rating.SuggestMargin < 1 {
		return ErrInvalidInput
	}
	return nil
}
