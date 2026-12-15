package rating

import (
	"testing"

	"arrange-matches-bwd/internal/domain"
)

var rules = domain.DefaultSettings().Rating

func TestNormalizedMargin(t *testing.T) {
	cases := []struct {
		s    domain.MatchScore
		want int
	}{
		{domain.MatchScore{A: 21, B: 17}, 4},
		{domain.MatchScore{A: 17, B: 21}, -4},
		{domain.MatchScore{A: 15, B: 11}, 6}, // 4 × 21/15 = 5.6
		{domain.MatchScore{A: 11, B: 15}, -6},
		{domain.MatchScore{A: 30, B: 29}, 1}, // 21/30 = 0.7
		{domain.MatchScore{A: 21, B: 0}, 21},
	}
	for _, c := range cases {
		if got := NormalizedMargin(c.s); got != c.want {
			t.Errorf("%v: got %d, want %d", c.s, got, c.want)
		}
	}
}

func TestAssess(t *testing.T) {
	tb, tbm, tby := domain.LevelTB, domain.LevelTBMinus, domain.LevelTBY
	// A (TB+TB = 10) vs B (TB-+TBY = 7): A expected to win by 3 × 2 = 6.
	a := Assess([2]domain.Level{tb, tb}, [2]domain.Level{tbm, tby}, domain.MatchScore{A: 21, B: 17}, rules)
	if a.Expected != 6 || a.Actual != 4 || a.Deviation != -2 || a.Suggest {
		t.Fatalf("close game: %+v", a)
	}
	// The weaker team wins 21-12: actual −9 for A, deviation −15.
	a = Assess([2]domain.Level{tb, tb}, [2]domain.Level{tbm, tby}, domain.MatchScore{A: 12, B: 21}, rules)
	if a.Deviation != -15 || !a.Suggest || a.Better != domain.TeamB {
		t.Fatalf("upset: %+v", a)
	}
	// Exactly at the margin suggests; one below does not.
	even := [2]domain.Level{tb, tb}
	if a = Assess(even, even, domain.MatchScore{A: 21, B: 13}, rules); !a.Suggest || a.Better != domain.TeamA {
		t.Fatalf("margin 8: %+v", a)
	}
	if a = Assess(even, even, domain.MatchScore{A: 21, B: 14}, rules); a.Suggest {
		t.Fatalf("margin 7: %+v", a)
	}
}

func TestLevelSteps(t *testing.T) {
	if l, ok := domain.LevelTBMinus.Up(); !ok || l != domain.LevelTB {
		t.Fatal("TB- up")
	}
	if l, ok := domain.LevelTBMinus.Down(); !ok || l != domain.LevelTBY {
		t.Fatal("TB- down")
	}
	if _, ok := domain.LevelTBPlus.Up(); ok {
		t.Fatal("TB+ has no level above")
	}
	if _, ok := domain.LevelY.Down(); ok {
		t.Fatal("Y has no level below")
	}
}
