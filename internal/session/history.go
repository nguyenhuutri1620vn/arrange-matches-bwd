package session

import (
	"context"

	"arrange-matches-bwd/internal/domain"
	"arrange-matches-bwd/internal/rating"
	"arrange-matches-bwd/internal/storage"
)

// LevelChange is one suggested step for one player.
type LevelChange struct {
	PlayerID int64
	Name     string
	Team     domain.Team
	From     domain.Level
	To       domain.Level
}

// LevelSuggestion follows a match whose score is far from what the levels
// predict. The host picks who, if anyone, changes: one doubles match cannot
// tell which teammate made the difference.
type LevelSuggestion struct {
	// Better is the team that did better than its levels say.
	Better domain.Team
	// Deviation is by how many points (21-point game) it beat expectations.
	Deviation int
	// Changes: the better team one level up, the other one level down,
	// leaving out players already at the top or bottom.
	Changes []LevelChange
}

type ScoreResult struct {
	Match      domain.MatchRecord
	Suggestion *LevelSuggestion
}

// SetScore records, changes or (with nil) clears the score of a finished
// match, and suggests level changes when the score is far from what the
// levels predict. Allowed after the session ended: the score touches no
// match count, money or matchmaking.
func (s *Service) SetScore(ctx context.Context, matchID int64, score *domain.MatchScore) (ScoreResult, error) {
	if score != nil {
		if err := score.Validate(); err != nil {
			return ScoreResult{}, err
		}
	}
	var (
		rec      domain.MatchRecord
		settings domain.Settings
	)
	err := s.store.InTx(ctx, func(q *storage.Queries) error {
		m, err := q.GetMatch(ctx, matchID)
		if err != nil {
			return err
		}
		if m.Status != domain.MatchFinished {
			return domain.ErrMatchNotFinished
		}
		if err := q.SetMatchScore(ctx, m.ID, score); err != nil {
			return err
		}
		recs, err := q.ListMatchRecords(ctx, storage.RecordFilter{MatchID: m.ID})
		if err != nil {
			return err
		}
		if len(recs) == 0 {
			return domain.ErrNotFound
		}
		rec = recs[0]
		settings, err = q.GetSettings(ctx)
		return err
	})
	if err != nil {
		return ScoreResult{}, err
	}
	return ScoreResult{Match: rec, Suggestion: suggest(rec, settings.Rating)}, nil
}

func suggest(rec domain.MatchRecord, r domain.RatingRules) *LevelSuggestion {
	if rec.Score == nil {
		return nil
	}
	var teams [2][]domain.Level
	for _, p := range rec.Players {
		i := 0
		if p.Team == domain.TeamB {
			i = 1
		}
		teams[i] = append(teams[i], p.Level)
	}
	if len(teams[0]) != 2 || len(teams[1]) != 2 {
		return nil
	}
	a := rating.Assess([2]domain.Level(teams[0]), [2]domain.Level(teams[1]), *rec.Score, r)
	if !a.Suggest {
		return nil
	}
	sg := &LevelSuggestion{Better: a.Better, Deviation: max(a.Deviation, -a.Deviation)}
	for _, p := range rec.Players {
		step := p.Level.Down
		if p.Team == a.Better {
			step = p.Level.Up
		}
		if to, ok := step(); ok {
			sg.Changes = append(sg.Changes, LevelChange{PlayerID: p.PlayerID, Name: p.Name, Team: p.Team, From: p.Level, To: to})
		}
	}
	if len(sg.Changes) == 0 {
		return nil
	}
	return sg
}

// LevelUpdate sets one player's level.
type LevelUpdate struct {
	PlayerID int64
	Level    domain.Level
}

// ChangeLevels applies the level changes the host picked, all or none.
// Proposals from now on use the new levels, also in the open session.
func (s *Service) ChangeLevels(ctx context.Context, updates []LevelUpdate) ([]domain.Player, error) {
	if len(updates) == 0 {
		return nil, domain.ErrInvalidInput
	}
	var out []domain.Player
	err := s.store.InTx(ctx, func(q *storage.Queries) error {
		for _, u := range updates {
			if !u.Level.Valid() {
				return domain.ErrInvalidLevel
			}
			p, err := q.GetPlayer(ctx, u.PlayerID)
			if err != nil {
				return err
			}
			if p.DeletedAt != nil {
				return domain.ErrPlayerDeleted
			}
			p.Level = u.Level
			if err := q.UpdatePlayer(ctx, p); err != nil {
				return err
			}
			out = append(out, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SessionMatches returns the session's finished matches, newest first.
func (s *Service) SessionMatches(ctx context.Context, sessionID int64) ([]domain.MatchRecord, error) {
	q := s.store.Q()
	if _, err := q.GetSession(ctx, sessionID); err != nil {
		return nil, err
	}
	return q.ListMatchRecords(ctx, storage.RecordFilter{SessionID: sessionID})
}

// PlayerHistory is a player's finished matches across sessions. Wins and
// Losses count only matches with a score.
type PlayerHistory struct {
	Matches []domain.MatchRecord
	Wins    int
	Losses  int
}

func (s *Service) PlayerMatches(ctx context.Context, playerID int64) (PlayerHistory, error) {
	q := s.store.Q()
	if _, err := q.GetPlayer(ctx, playerID); err != nil {
		return PlayerHistory{}, err
	}
	recs, err := q.ListMatchRecords(ctx, storage.RecordFilter{PlayerID: playerID})
	if err != nil {
		return PlayerHistory{}, err
	}
	h := PlayerHistory{Matches: recs}
	for _, r := range recs {
		if r.Score == nil {
			continue
		}
		for _, p := range r.Players {
			if p.PlayerID != playerID {
				continue
			}
			if p.Team == r.Score.Winner() {
				h.Wins++
			} else {
				h.Losses++
			}
		}
	}
	return h, nil
}
