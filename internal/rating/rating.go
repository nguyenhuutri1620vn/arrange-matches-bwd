// Package rating compares a scored match with what the players' levels
// predict, to suggest level changes the host may accept. It never changes
// a level by itself.
package rating

import "arrange-matches-bwd/internal/domain"

// gamePoints is the game length margins are scaled to, so games to 15 or
// 21 compare alike.
const gamePoints = 21

// Assessment of one match, from team A's side.
type Assessment struct {
	// Expected is the margin team A should win by given the levels.
	Expected int
	// Actual is team A's real margin, scaled to a 21-point game.
	Actual int
	// Deviation is Actual − Expected: positive when team A did better
	// than its levels say.
	Deviation int
	// Suggest is true when the deviation reaches the suggestion margin.
	Suggest bool
	// Better is the team that did better than expected; set only when
	// Suggest is true.
	Better domain.Team
}

// NormalizedMargin is team A's margin scaled to a 21-point game, rounded
// half away from zero, in integers only. The score must be valid.
func NormalizedMargin(s domain.MatchScore) int {
	winner := max(s.A, s.B)
	m := (s.A - s.B) * gamePoints
	if m < 0 {
		return -((-m*2 + winner) / (2 * winner))
	}
	return (m*2 + winner) / (2 * winner)
}

func Assess(teamA, teamB [2]domain.Level, s domain.MatchScore, r domain.RatingRules) Assessment {
	diff := teamA[0].Score() + teamA[1].Score() - teamB[0].Score() - teamB[1].Score()
	a := Assessment{Expected: diff * r.PointsPerLevel, Actual: NormalizedMargin(s)}
	a.Deviation = a.Actual - a.Expected
	if abs(a.Deviation) >= r.SuggestMargin {
		a.Suggest = true
		a.Better = domain.TeamA
		if a.Deviation < 0 {
			a.Better = domain.TeamB
		}
	}
	return a
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
