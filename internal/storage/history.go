package storage

import (
	"context"
	"database/sql"

	"arrange-matches-bwd/internal/domain"
)

// SetMatchScore stores a match's score; nil clears it.
func (q *Queries) SetMatchScore(ctx context.Context, matchID int64, s *domain.MatchScore) error {
	var a, b sql.NullInt64
	if s != nil {
		a = sql.NullInt64{Int64: int64(s.A), Valid: true}
		b = sql.NullInt64{Int64: int64(s.B), Valid: true}
	}
	_, err := q.db.ExecContext(ctx, `UPDATE matches SET score_a = ?, score_b = ? WHERE id = ?`, a, b, matchID)
	return err
}

// RecordFilter narrows ListMatchRecords; zero fields do not filter.
type RecordFilter struct {
	MatchID   int64
	SessionID int64
	PlayerID  int64
}

// ListMatchRecords returns finished matches with their players, most
// recently started first. Players deleted from the address book still show.
func (q *Queries) ListMatchRecords(ctx context.Context, f RecordFilter) ([]domain.MatchRecord, error) {
	where, args := `m.status = ?`, []any{domain.MatchFinished}
	if f.MatchID != 0 {
		where, args = where+` AND m.id = ?`, append(args, f.MatchID)
	}
	if f.SessionID != 0 {
		where, args = where+` AND m.session_id = ?`, append(args, f.SessionID)
	}
	if f.PlayerID != 0 {
		where += ` AND m.id IN (SELECT mp2.match_id FROM match_players mp2
			JOIN session_players sp2 ON sp2.id = mp2.session_player_id WHERE sp2.player_id = ?)`
		args = append(args, f.PlayerID)
	}
	rows, err := q.db.QueryContext(ctx,
		`SELECT m.id, m.session_id, s.date, c.idx, m.started_at, m.finished_at, m.score_a, m.score_b,
		        mp.session_player_id, sp.player_id, p.name, p.gender, p.level, mp.team
		 FROM matches m
		 JOIN sessions s ON s.id = m.session_id
		 JOIN courts c ON c.id = m.court_id
		 JOIN match_players mp ON mp.match_id = m.id
		 JOIN session_players sp ON sp.id = mp.session_player_id
		 JOIN players p ON p.id = sp.player_id
		 WHERE `+where+`
		 ORDER BY m.started_at DESC, m.id DESC, mp.team, mp.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.MatchRecord{}
	for rows.Next() {
		var (
			r                 domain.MatchRecord
			p                 domain.MatchRecordPlayer
			started, finished sql.NullInt64
			scoreA, scoreB    sql.NullInt64
		)
		if err := rows.Scan(&r.ID, &r.SessionID, &r.SessionDate, &r.CourtIndex, &started, &finished, &scoreA, &scoreB,
			&p.SessionPlayerID, &p.PlayerID, &p.Name, &p.Gender, &p.Level, &p.Team); err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || out[n-1].ID != r.ID {
			r.StartedAt, r.FinishedAt = timePtr(started), timePtr(finished)
			if scoreA.Valid && scoreB.Valid {
				r.Score = &domain.MatchScore{A: int(scoreA.Int64), B: int(scoreB.Int64)}
			}
			out = append(out, r)
		}
		last := &out[len(out)-1]
		last.Players = append(last.Players, p)
	}
	return out, rows.Err()
}
