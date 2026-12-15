package session

import (
	"context"

	"arrange-matches-bwd/internal/domain"
	"arrange-matches-bwd/internal/storage"
)

// SetScore records, changes or (with nil) clears the score of a finished
// match. Allowed after the session ended: the score touches no match
// count, money or matchmaking.
func (s *Service) SetScore(ctx context.Context, matchID int64, score *domain.MatchScore) (domain.MatchRecord, error) {
	if score != nil {
		if err := score.Validate(); err != nil {
			return domain.MatchRecord{}, err
		}
	}
	var rec domain.MatchRecord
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
		return nil
	})
	return rec, err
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
