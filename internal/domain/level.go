package domain

// Level is a player's skill tier. The stored value is the display code.
type Level string

const (
	LevelY       Level = "Y"
	LevelYPlus   Level = "Y+"
	LevelTBY     Level = "TBY"
	LevelTBMinus Level = "TB-"
	LevelTB      Level = "TB"
	LevelTBPlus  Level = "TB+"
)

var levelScores = map[Level]int{
	LevelY:       1,
	LevelYPlus:   2,
	LevelTBY:     3,
	LevelTBMinus: 4,
	LevelTB:      5,
	LevelTBPlus:  6,
}

// Levels returns all levels from weakest to strongest.
func Levels() []Level {
	return []Level{LevelY, LevelYPlus, LevelTBY, LevelTBMinus, LevelTB, LevelTBPlus}
}

// Score is the numeric strength used for balancing. Invalid levels score 0.
func (l Level) Score() int { return levelScores[l] }

// Up is the next level above; false at the top or for an invalid level.
func (l Level) Up() (Level, bool) { return l.step(1) }

// Down is the next level below; false at the bottom or for an invalid level.
func (l Level) Down() (Level, bool) { return l.step(-1) }

func (l Level) step(d int) (Level, bool) {
	all := Levels()
	i := l.Score() - 1 + d
	if !l.Valid() || i < 0 || i >= len(all) {
		return l, false
	}
	return all[i], true
}

func (l Level) Valid() bool {
	_, ok := levelScores[l]
	return ok
}

type Gender string

const (
	GenderMale   Gender = "M"
	GenderFemale Gender = "F"
)

func (g Gender) Valid() bool { return g == GenderMale || g == GenderFemale }
