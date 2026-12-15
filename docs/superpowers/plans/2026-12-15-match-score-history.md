# Match Score & History Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Host records a score for finished matches and browses match history per session and per player.

**Architecture:** Two nullable columns on `matches`; a `domain.MatchScore` value type; `session` usecases for setting a score and reading history (one joined query in `storage`); thin HTTP handlers; React views on the session and players pages.

**Tech Stack:** Go, SQLite (modernc), React + Vite + TS.

**Spec:** `docs/superpowers/specs/2026-12-15-match-score-history-design.md`

## Global Constraints

- Matchmaking (`internal/matchmaking`) is not touched.
- Score: integers 0..99 each side, no tie; both NULL or both set.
- Only `FINISHED` matches take a score; allowed after the session ended.
- UI copy in Vietnamese; errors shown in Vietnamese; buttons ≥ 44px.
- Times stored UTC, shown `Asia/Ho_Chi_Minh`.

## Review Focus

- Setting a score on a DRAFT/ONGOING match → `ErrMatchNotFinished` (test in Task 2).
- Clearing a score (null body) → score back to NULL (test in Task 2).
- Player deleted from the address book → history still lists them (query joins `players` without filtering `deleted_at`).
- Old seeded sessions with no matches → empty list, not null, in JSON (`[]`).
- Ended session → score still editable (test in Task 2).

---

### Task 1: Requirement doc + migration + domain score

**Files:** `docs/raw_requirement.md`, `migrations/0004_match_score.sql`, `internal/domain/session.go`, `internal/domain/errors.go`, `internal/domain/domain_test.go`

**Produces:** `type MatchScore struct{ A, B int }`, `func (s MatchScore) Validate() error`, `func (s MatchScore) Winner() Team`; `Match.Score *MatchScore`; `ErrInvalidScore`, `ErrMatchNotFinished`.

- [ ] Doc: add score + history to 5.x and change log.
- [ ] Test `TestMatchScoreValidate`: {21,17} ok, {17,21} ok, {21,21} `ErrInvalidScore`, {-1,5} and {100,3} `ErrInvalidScore`.
- [ ] Implement; migration adds `score_a`, `score_b` INTEGER with CHECK.
- [ ] `go test ./internal/domain/`, commit.

### Task 2: Storage + session usecases

**Files:** `internal/storage/sessions.go`, new `internal/storage/history.go`, new `internal/session/history.go`, `internal/session/service_test.go`

**Produces:**
- `storage.(*Queries).SetMatchScore(ctx, id int64, s *domain.MatchScore) error`
- `storage.(*Queries).ListMatchRecords(ctx, sessionID, playerID int64) ([]domain.MatchRecord, error)` (0 = no filter; FINISHED only; newest first)
- `domain.MatchRecord{ID, SessionID int64; SessionDate string; CourtIndex int; StartedAt, FinishedAt *time.Time; Score *MatchScore; Players []MatchRecordPlayer}`; `MatchRecordPlayer{SessionPlayerID, PlayerID int64; Name string; Gender; Level; Team}`
- `session.(*Service).SetScore(ctx, matchID int64, s *domain.MatchScore) (domain.MatchRecord, error)`
- `session.(*Service).SessionMatches(ctx, sessionID int64) ([]domain.MatchRecord, error)`
- `session.(*Service).PlayerMatches(ctx, playerID int64) (PlayerHistory, error)`; `PlayerHistory{Matches []domain.MatchRecord; Wins, Losses int}`

- [ ] Test `TestMatchScoreAndHistory`: finish a match → SessionMatches has 1 record with 4 players, nil score; SetScore on draft → `ErrMatchNotFinished`; SetScore {21,15} → record score; PlayerMatches of a team-A player → Wins 1; End session, SetScore {10,21} still works, Losses 1; SetScore nil clears.
- [ ] Implement, `go test ./...`, commit.

### Task 3: HTTP API

**Files:** `internal/httpapi/server.go`, `handlers.go`, `dto.go`, `server_test.go`

- [ ] Routes: `PUT /api/matches/{id}/score` (body `{"score_a":21,"score_b":17}` or `{"score_a":null,"score_b":null}`), `GET /api/sessions/{id}/matches`, `GET /api/players/{id}/matches`.
- [ ] DTO `matchRecordDTO` with `team_a`/`team_b` arrays of `{session_player_id, player_id, name, gender, level}`, `score_a`/`score_b` nullable, `court_index`, `session_date`, `started_at`, `finished_at`.
- [ ] Test round-trip in `server_test.go`; `go test ./...`; commit.

### Task 4: Web UI

**Files:** `web/src/api.ts`, `web/src/pages/SessionPage.tsx`, `web/src/pages/PlayersPage.tsx`, new `web/src/history.tsx`, `web/src/styles.css`

- [ ] `api.sessionMatches`, `api.playerMatches`, `api.setScore`.
- [ ] `MatchHistory` list (court, VN time, two teams, score or "Nhập tỉ số") + `ScoreDialog` (two number inputs, "Lưu", "Xóa tỉ số").
- [ ] Session page: "Lịch sử trận" section, refreshed on each poll when match count changes.
- [ ] Players page: per-player history with "Thắng X · Thua Y".
- [ ] `npm run build`, check at 375px in browser, commit.
