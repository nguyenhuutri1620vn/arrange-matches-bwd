package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"arrange-matches-bwd/internal/domain"
	"arrange-matches-bwd/internal/storage"
)

type fixture struct {
	t     *testing.T
	ctx   context.Context
	store *storage.Store
	svc   *Service
	clock time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	store, err := storage.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	f := &fixture{t: t, ctx: ctx, store: store, clock: time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)}
	// Each call to the clock advances one second so queue order is stable.
	f.svc = New(store, func() time.Time {
		f.clock = f.clock.Add(time.Second)
		return f.clock
	})
	return f
}

func (f *fixture) player(name string, g domain.Gender, l domain.Level, regular bool) domain.Player {
	f.t.Helper()
	p, err := f.svc.CreatePlayer(f.ctx, domain.Player{Name: name, Gender: g, Level: l, IsRegular: regular})
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

// open starts a session and checks in n men of level TB.
func (f *fixture) open(courts, n int) *State {
	f.t.Helper()
	state, err := f.svc.Create(f.ctx, CreateParams{CourtCount: courts})
	if err != nil {
		f.t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		p := f.player("P"+string(rune('A'+i)), domain.GenderMale, domain.LevelTB, false)
		if state, err = f.svc.CheckIn(f.ctx, state.Session.ID, p.ID, GroupChoice{}); err != nil {
			f.t.Fatal(err)
		}
	}
	return state
}

func (f *fixture) must(state *State, err error) *State {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
	return state
}

func countStatus(s *State, status domain.PlayerStatus) int {
	n := 0
	for _, p := range s.Players {
		if p.Status == status {
			n++
		}
	}
	return n
}

func findPlayer(s *State, id int64) PlayerView {
	for _, p := range s.Players {
		if p.ID == id {
			return p
		}
	}
	return PlayerView{}
}

func TestOnlyOneOpenSession(t *testing.T) {
	f := newFixture(t)
	f.open(1, 0)
	if _, err := f.svc.Create(f.ctx, CreateParams{CourtCount: 1}); !errors.Is(err, domain.ErrSessionAlreadyOpen) {
		t.Fatalf("want ErrSessionAlreadyOpen, got %v", err)
	}
	if _, err := f.svc.Create(f.ctx, CreateParams{CourtCount: 4}); !errors.Is(err, domain.ErrInvalidCourtCount) {
		t.Fatalf("want ErrInvalidCourtCount, got %v", err)
	}
}

func TestMatchLifecycle(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, 6)
	court := state.Courts[0]

	// Propose: a DRAFT holds four players, who stay WAITING.
	state = f.must(f.svc.Propose(f.ctx, court.ID))
	draft := state.Courts[0].Match
	if draft == nil || draft.Status != domain.MatchDraft || len(draft.Players) != 4 {
		t.Fatalf("no draft after propose: %+v", draft)
	}
	if state.Courts[0].Status != domain.CourtEmpty || countStatus(state, domain.PlayerWaiting) != 6 {
		t.Fatal("draft must not change court or player status")
	}
	held := 0
	for _, p := range state.Players {
		if p.Held {
			held++
		}
	}
	if held != 4 {
		t.Fatalf("held = %d, want 4", held)
	}
	if _, err := f.svc.Propose(f.ctx, court.ID); !errors.Is(err, domain.ErrCourtNotEmpty) {
		t.Fatalf("second draft on the same court: %v", err)
	}

	// Confirm: match ONGOING, court IN_USE, four PLAYING, others rest +1.
	state = f.must(f.svc.Confirm(f.ctx, draft.ID, false))
	if m := state.Courts[0].Match; m == nil || m.Status != domain.MatchOngoing || m.StartedAt == nil {
		t.Fatalf("match not ongoing: %+v", m)
	}
	if state.Courts[0].Status != domain.CourtInUse {
		t.Fatal("court not IN_USE")
	}
	if countStatus(state, domain.PlayerPlaying) != 4 || countStatus(state, domain.PlayerWaiting) != 2 {
		t.Fatal("want 4 playing and 2 waiting")
	}
	for _, p := range state.Players {
		wantRest := 1
		if p.Status == domain.PlayerPlaying {
			wantRest = 0
		}
		if p.ConsecutiveRest != wantRest {
			t.Fatalf("%s rest = %d, want %d", p.Name, p.ConsecutiveRest, wantRest)
		}
	}
	if _, err := f.svc.Confirm(f.ctx, draft.ID, false); !errors.Is(err, domain.ErrMatchNotDraft) {
		t.Fatalf("confirming twice: %v", err)
	}

	// Finish: court EMPTY, four back to WAITING with one match each.
	matchID := draft.ID
	state = f.must(f.svc.Finish(f.ctx, matchID))
	if state.Courts[0].Status != domain.CourtEmpty {
		t.Fatal("court not EMPTY after finish")
	}
	if countStatus(state, domain.PlayerWaiting) != 6 || countStatus(state, domain.PlayerPlaying) != 0 {
		t.Fatal("players not back in the queue")
	}
	played := 0
	for _, mp := range draft.Players {
		if findPlayer(state, mp.SessionPlayerID).MatchesPlayed == 1 {
			played++
		}
	}
	if played != 4 {
		t.Fatalf("matches counted for %d players, want 4", played)
	}
	if _, err := f.svc.Finish(f.ctx, matchID); !errors.Is(err, domain.ErrMatchNotOngoing) {
		t.Fatalf("finishing twice: %v", err)
	}

	// Finishing prepares the next proposal, led by the two who sat out.
	next := state.Courts[0].Match
	if next == nil || next.Status != domain.MatchDraft {
		t.Fatalf("no follow-up proposal: %+v", next)
	}
	fresh := 0
	for _, mp := range next.Players {
		if findPlayer(state, mp.SessionPlayerID).MatchesPlayed == 0 {
			fresh++
		}
	}
	if fresh != 2 {
		t.Fatalf("follow-up proposal has %d players with no match, want both", fresh)
	}
}

func TestDraftHoldsPlayersAcrossCourts(t *testing.T) {
	f := newFixture(t)
	state := f.open(2, 8)
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	state = f.must(f.svc.Propose(f.ctx, state.Courts[1].ID))
	seen := map[int64]bool{}
	for _, c := range state.Courts {
		for _, mp := range c.Match.Players {
			if seen[mp.SessionPlayerID] {
				t.Fatalf("player %d is in two proposals", mp.SessionPlayerID)
			}
			seen[mp.SessionPlayerID] = true
		}
	}

	// Dismissing frees the players and records nothing.
	state = f.must(f.svc.DismissDraft(f.ctx, state.Courts[1].Match.ID))
	if state.Courts[1].Match != nil {
		t.Fatal("draft still there after dismiss")
	}
	for _, p := range state.Players {
		if p.MatchesPlayed != 0 || p.ConsecutiveRest != 0 {
			t.Fatalf("dismiss changed counters of %s", p.Name)
		}
	}
}

func TestProposeNeedsFourFreePlayers(t *testing.T) {
	f := newFixture(t)
	state := f.open(2, 6)
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	if _, err := f.svc.Propose(f.ctx, state.Courts[1].ID); !errors.Is(err, domain.ErrNotEnoughPlayers) {
		t.Fatalf("want ErrNotEnoughPlayers with 2 free players, got %v", err)
	}
}

func TestSwapChecksGenderAndWarnsOnLevel(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, 4)
	sid := state.Session.ID
	woman := f.player("Lan", domain.GenderFemale, domain.LevelTB, false)
	weak := f.player("Khoa", domain.GenderMale, domain.LevelY, false)
	state = f.must(f.svc.CheckIn(f.ctx, sid, woman.ID, GroupChoice{}))
	state = f.must(f.svc.CheckIn(f.ctx, sid, weak.ID, GroupChoice{}))
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	draft := state.Courts[0].Match
	out := draft.Players[0].SessionPlayerID

	var womanSP, weakSP int64
	for _, p := range state.Players {
		switch p.PlayerID {
		case woman.ID:
			womanSP = p.ID
		case weak.ID:
			weakSP = p.ID
		}
	}

	// 3 men + 1 woman of the same level: hard block, draft unchanged.
	if _, err := f.svc.SwapDraftPlayer(f.ctx, draft.ID, out, womanSP); !errors.Is(err, domain.ErrInvalidGenderLineup) {
		t.Fatalf("want ErrInvalidGenderLineup, got %v", err)
	}
	state = f.must(f.svc.Current(f.ctx))
	if got := state.Courts[0].Match.Players[0].SessionPlayerID; got != out {
		t.Fatal("blocked swap still changed the draft")
	}

	// TB,TB,TB + Y: allowed, flagged unbalanced (5+5 vs 5+1).
	state = f.must(f.svc.SwapDraftPlayer(f.ctx, draft.ID, out, weakSP))
	m := state.Courts[0].Match
	if m.Balanced || m.Diff != 4 {
		t.Fatalf("want unbalanced diff 4, got diff %d balanced %v", m.Diff, m.Balanced)
	}
	if _, err := f.svc.Confirm(f.ctx, draft.ID, false); !errors.Is(err, domain.ErrUnbalancedLineup) {
		t.Fatalf("want ErrUnbalancedLineup without force, got %v", err)
	}
	state = f.must(f.svc.Confirm(f.ctx, draft.ID, true))
	if state.Courts[0].Match.Status != domain.MatchOngoing {
		t.Fatal("forced confirm did not start the match")
	}
}

func TestSwapRejectsUnavailablePlayers(t *testing.T) {
	f := newFixture(t)
	state := f.open(2, 9)
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	state = f.must(f.svc.Propose(f.ctx, state.Courts[1].ID))
	d1, d2 := state.Courts[0].Match, state.Courts[1].Match

	// A player held by the other court's proposal.
	if _, err := f.svc.SwapDraftPlayer(f.ctx, d1.ID, d1.Players[0].SessionPlayerID, d2.Players[0].SessionPlayerID); !errors.Is(err, domain.ErrPlayerHeld) {
		t.Fatalf("want ErrPlayerHeld, got %v", err)
	}
	// A resting player.
	var free int64
	for _, p := range state.Players {
		if !p.Held {
			free = p.ID
		}
	}
	f.must(f.svc.SetPlayerStatus(f.ctx, free, domain.PlayerResting))
	if _, err := f.svc.SwapDraftPlayer(f.ctx, d1.ID, d1.Players[0].SessionPlayerID, free); !errors.Is(err, domain.ErrPlayerNotWaiting) {
		t.Fatalf("want ErrPlayerNotWaiting, got %v", err)
	}
}

func TestRestingRules(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, 5)
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	draft := state.Courts[0].Match
	heldID := draft.Players[0].SessionPlayerID

	// Resting a held player drops the proposal.
	state = f.must(f.svc.SetPlayerStatus(f.ctx, heldID, domain.PlayerResting))
	if state.Courts[0].Match != nil {
		t.Fatal("proposal survived its player going to rest")
	}
	// With four left waiting, a new match starts; the resting player
	// accumulates no rest.
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	state = f.must(f.svc.Confirm(f.ctx, state.Courts[0].Match.ID, false))
	if p := findPlayer(state, heldID); p.ConsecutiveRest != 0 || p.Status != domain.PlayerResting {
		t.Fatalf("resting player: %+v", p.SessionPlayer)
	}
	// A playing player cannot be set to rest by the host.
	playing := state.Courts[0].Match.Players[0].SessionPlayerID
	if _, err := f.svc.SetPlayerStatus(f.ctx, playing, domain.PlayerResting); !errors.Is(err, domain.ErrPlayerPlaying) {
		t.Fatalf("want ErrPlayerPlaying, got %v", err)
	}
	// Coming back re-queues at the end.
	before := findPlayer(state, heldID).QueuedAt
	state = f.must(f.svc.SetPlayerStatus(f.ctx, heldID, domain.PlayerWaiting))
	if p := findPlayer(state, heldID); p.Status != domain.PlayerWaiting || !p.QueuedAt.After(before) {
		t.Fatalf("resume did not re-queue: %+v", p.SessionPlayer)
	}
}

func TestLateCheckInGetsPriorityOffset(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, 4)
	sid := state.Session.ID
	for i := 0; i < 2; i++ {
		state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
		state = f.must(f.svc.Confirm(f.ctx, state.Courts[0].Match.ID, false))
		state = f.must(f.svc.Finish(f.ctx, state.Courts[0].Match.ID))
		// Finish prepared the next proposal; drop it to loop cleanly.
		state = f.must(f.svc.DismissDraft(f.ctx, state.Courts[0].Match.ID))
	}
	late := f.player("Muộn", domain.GenderMale, domain.LevelTB, false)
	state = f.must(f.svc.CheckIn(f.ctx, sid, late.ID, GroupChoice{}))
	for _, p := range state.Players {
		if p.PlayerID == late.ID {
			if p.PriorityOffset != 2 || p.MatchesPlayed != 0 {
				t.Fatalf("late player offset %d matches %d, want offset 2 matches 0", p.PriorityOffset, p.MatchesPlayed)
			}
		}
	}
	if _, err := f.svc.CheckIn(f.ctx, sid, late.ID, GroupChoice{}); !errors.Is(err, domain.ErrAlreadyCheckedIn) {
		t.Fatalf("want ErrAlreadyCheckedIn, got %v", err)
	}
}

func TestRemovePlayerOnlyBeforeAnyMatch(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, 5)
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	var free, held int64
	for _, p := range state.Players {
		if p.Held {
			held = p.ID
		} else {
			free = p.ID
		}
	}
	if _, err := f.svc.RemovePlayer(f.ctx, held); !errors.Is(err, domain.ErrPlayerHasPlayed) {
		t.Fatalf("removed a player held by a proposal: %v", err)
	}
	state = f.must(f.svc.RemovePlayer(f.ctx, free))
	if len(state.Players) != 4 {
		t.Fatalf("players = %d, want 4", len(state.Players))
	}
}

func TestCourtCountChanges(t *testing.T) {
	f := newFixture(t)
	state := f.open(2, 8)
	sid := state.Session.ID
	state = f.must(f.svc.Propose(f.ctx, state.Courts[1].ID))

	// Court 2 has a proposal: cannot close it.
	if _, err := f.svc.SetCourtCount(f.ctx, sid, 1); !errors.Is(err, domain.ErrCourtBusy) {
		t.Fatalf("want ErrCourtBusy for a court with a draft, got %v", err)
	}
	state = f.must(f.svc.Confirm(f.ctx, state.Courts[1].Match.ID, false))
	if _, err := f.svc.SetCourtCount(f.ctx, sid, 1); !errors.Is(err, domain.ErrCourtBusy) {
		t.Fatalf("want ErrCourtBusy for a court in use, got %v", err)
	}
	state = f.must(f.svc.SetCourtCount(f.ctx, sid, 3))
	if len(state.Courts) != 3 {
		t.Fatalf("courts = %d, want 3", len(state.Courts))
	}
	// Court 3 is empty: closing it is fine.
	state = f.must(f.svc.SetCourtCount(f.ctx, sid, 2))
	if len(state.Courts) != 2 {
		t.Fatalf("courts = %d, want 2", len(state.Courts))
	}
}

func TestEndSession(t *testing.T) {
	f := newFixture(t)
	courtFee := int64(110000)
	state := f.must(f.svc.Create(f.ctx, CreateParams{CourtCount: 2, CourtFee: &courtFee}))
	sid := state.Session.ID
	add := func(name string, g domain.Gender, regular bool) {
		p := f.player(name, g, domain.LevelTB, regular)
		state = f.must(f.svc.CheckIn(f.ctx, sid, p.ID, GroupChoice{}))
	}
	for _, n := range []string{"A", "B", "C", "D", "E", "F"} {
		add(n, domain.GenderMale, false)
	}
	add("Nữ1", domain.GenderFemale, false)
	add("Nữ2", domain.GenderFemale, false)
	add("Cố định", domain.GenderMale, true)

	// 6 casual men + 2 casual women; the regular owes nothing.
	if state.Fees.Expected != 6*70000+2*60000 {
		t.Fatalf("expected fees = %d", state.Fees.Expected)
	}
	paid := true
	for _, p := range state.Players[:3] {
		state = f.must(f.svc.SetPayment(f.ctx, p.ID, PaymentUpdate{IsPaid: &paid}))
	}

	// One running match and one proposal at the end.
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	state = f.must(f.svc.Confirm(f.ctx, state.Courts[0].Match.ID, false))
	state = f.must(f.svc.Propose(f.ctx, state.Courts[1].ID))
	ongoing := state.Courts[0].Match

	state = f.must(f.svc.End(f.ctx, sid))
	if state.Session.Status != domain.SessionEnded || state.Session.EndTime == nil {
		t.Fatal("session not ended")
	}
	for _, c := range state.Courts {
		if c.Status != domain.CourtEmpty || c.Match != nil {
			t.Fatalf("court %d not cleared", c.Index)
		}
	}
	for _, mp := range ongoing.Players {
		if p := findPlayer(state, mp.SessionPlayerID); p.MatchesPlayed != 1 || p.Status != domain.PlayerWaiting {
			t.Fatalf("running match not counted for %s", p.Name)
		}
	}
	if drafts, _ := f.store.Q().ListMatches(f.ctx, sid, domain.MatchDraft); len(drafts) != 0 {
		t.Fatal("draft not deleted at session end")
	}

	txs, err := f.store.Q().ListTransactions(f.ctx, storage.TransactionFilter{SessionID: sid})
	if err != nil {
		t.Fatal(err)
	}
	var income, rent int64
	for _, tx := range txs {
		switch tx.Category {
		case domain.CatSessionFee:
			income = tx.Amount
		case domain.CatCourtRent:
			rent = tx.Amount
		}
	}
	if income != 3*70000 || rent != 2*courtFee || len(txs) != 2 {
		t.Fatalf("income %d rent %d (%d transactions)", income, rent, len(txs))
	}

	// Editing payment after the end keeps the income in sync.
	state = f.must(f.svc.SetPayment(f.ctx, state.Players[6].ID, PaymentUpdate{IsPaid: &paid}))
	discount := int64(50000)
	state = f.must(f.svc.SetPayment(f.ctx, state.Players[0].ID, PaymentUpdate{SetFeeOverride: true, FeeOverride: &discount}))
	tx, err := f.store.Q().GetAutoSessionFee(f.ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(50000 + 2*70000 + 60000); tx.Amount != want || state.Fees.Collected != want {
		t.Fatalf("synced income %d, state %d, want %d", tx.Amount, state.Fees.Collected, want)
	}

	// An ended session accepts no play changes, and a new one can open.
	if _, err := f.svc.Propose(f.ctx, state.Courts[0].ID); !errors.Is(err, domain.ErrSessionEnded) {
		t.Fatalf("want ErrSessionEnded, got %v", err)
	}
	if _, err := f.svc.Create(f.ctx, CreateParams{CourtCount: 1}); err != nil {
		t.Fatalf("new session after end: %v", err)
	}
}

func TestProposeAvoidsRecentTeammates(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, 4)
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	first := state.Courts[0].Match
	state = f.must(f.svc.Confirm(f.ctx, first.ID, false))
	state = f.must(f.svc.Finish(f.ctx, first.ID))
	second := state.Courts[0].Match
	if second == nil {
		t.Fatal("no follow-up proposal")
	}
	team := func(m *MatchView, id int64) domain.Team {
		for _, mp := range m.Players {
			if mp.SessionPlayerID == id {
				return mp.Team
			}
		}
		return ""
	}
	a, b := first.Players[0].SessionPlayerID, first.Players[1].SessionPlayerID
	if team(first, a) != team(first, b) {
		t.Fatal("test assumes the first two listed players are teammates")
	}
	if team(second, a) == team(second, b) {
		t.Fatal("same four players, equal levels: teammates should be reshuffled")
	}
}

func TestSeedIsIdempotent(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < 2; i++ {
		if err := f.store.Seed(f.ctx); err != nil {
			t.Fatal(err)
		}
	}
	players, err := f.svc.ListPlayers(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	// 3 regulars + the five casual players of 2026-11-11.
	if len(players) != 8 {
		t.Fatalf("players = %d, want 8", len(players))
	}
	txs, err := f.store.Q().ListTransactions(f.ctx, storage.TransactionFilter{Month: "2026-11"})
	if err != nil {
		t.Fatal(err)
	}
	// 3 monthly fees, 2 past fees, 1 rent, 3 setup expenses, 1 auto fee.
	if len(txs) != 10 {
		t.Fatalf("transactions = %d, want 10", len(txs))
	}
}

// The recount rewrites a trial session held on 2026-11-11, still open or
// already ended with court rent, into the real one; the host can then
// mark the casual players as paid.
func TestSeedRewritesTrialSessionOf20261111(t *testing.T) {
	for _, ended := range []bool{false, true} {
		f := newFixture(t)
		f.clock = time.Date(2026, 11, 11, 11, 0, 0, 0, time.UTC)
		rent := int64(220000)
		state, err := f.svc.Create(f.ctx, CreateParams{CourtCount: 2, CourtFee: &rent})
		if err != nil {
			t.Fatal(err)
		}
		trialID := state.Session.ID
		for i := 0; i < 4; i++ {
			p := f.player("Thử "+string(rune('A'+i)), domain.GenderMale, domain.LevelTB, false)
			state = f.must(f.svc.CheckIn(f.ctx, trialID, p.ID, GroupChoice{}))
		}
		state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
		if ended {
			f.must(f.svc.End(f.ctx, trialID))
		}
		if err := f.store.Seed(f.ctx); err != nil {
			t.Fatal(err)
		}

		sess, err := f.store.Q().GetSession(f.ctx, trialID)
		if err != nil || sess.Status != domain.SessionEnded || sess.CourtFee != 0 {
			t.Fatalf("ended=%v: session %+v, %v", ended, sess, err)
		}
		sessions, err := f.store.Q().ListSessionsInMonth(f.ctx, "2026-11")
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, x := range sessions {
			if x.Date == "2026-11-11" {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("ended=%v: %d sessions on 2026-11-11", ended, n)
		}
		if ms, err := f.store.Q().ListMatches(f.ctx, trialID); err != nil || len(ms) != 0 {
			t.Fatalf("ended=%v: trial matches left: %d, %v", ended, len(ms), err)
		}
		txs, err := f.store.Q().ListTransactions(f.ctx, storage.TransactionFilter{Month: "2026-11"})
		if err != nil {
			t.Fatal(err)
		}
		for _, tx := range txs {
			if tx.SessionID != nil && *tx.SessionID == trialID && tx.Category == domain.CatCourtRent {
				t.Fatalf("ended=%v: court rent kept: %+v", ended, tx)
			}
		}
		players, err := f.store.Q().ListSessionPlayers(f.ctx, trialID)
		if err != nil || len(players) != 5 || players[4].Name != "VL nữ 1" {
			t.Fatalf("ended=%v: players %+v, %v", ended, players, err)
		}
		paid := true
		f.must(f.svc.SetPayment(f.ctx, players[4].ID, PaymentUpdate{IsPaid: &paid}))
		fee, err := f.store.Q().GetAutoSessionFee(f.ctx, trialID)
		if err != nil || fee.Amount != 60000 {
			t.Fatalf("ended=%v: auto fee %+v, %v; want 60000", ended, fee, err)
		}
	}
}

// newGroup puts the session players in a new group and returns its ID.
func (f *fixture) newGroup(ids ...int64) int64 {
	f.t.Helper()
	state := f.must(f.svc.SetPlayerGroup(f.ctx, ids[0], GroupChoice{New: true}))
	g := int64(playerView(state, ids[0]).Group)
	for _, id := range ids[1:] {
		f.must(f.svc.SetPlayerGroup(f.ctx, id, GroupChoice{ID: g}))
	}
	return g
}

func playerView(s *State, id int64) PlayerView {
	for _, p := range s.Players {
		if p.ID == id {
			return p
		}
	}
	return PlayerView{}
}

func groupOf(s *State, id int64) domain.SessionGroup {
	for _, g := range s.Groups {
		if g.ID == id {
			return g
		}
	}
	return domain.SessionGroup{}
}

func teamOf(m *MatchView, id int64) domain.Team {
	for _, mp := range m.Players {
		if mp.SessionPlayerID == id {
			return mp.Team
		}
	}
	return ""
}

// playRound proposes, confirms and finishes one match on the court.
func (f *fixture) playRound(courtIdx int) (*State, *MatchView) {
	f.t.Helper()
	state, err := f.svc.Current(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	// Finishing a match already proposes the next one on its court.
	if state.Courts[courtIdx].Match == nil {
		state = f.must(f.svc.Propose(f.ctx, state.Courts[courtIdx].ID))
	}
	m := state.Courts[courtIdx].Match
	f.must(f.svc.Confirm(f.ctx, m.ID, false))
	return f.must(f.svc.Finish(f.ctx, m.ID)), m
}

func TestPairAlternatesTogetherAndApart(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, 4)
	a, b := state.Players[0].ID, state.Players[3].ID
	g := f.newGroup(a, b)
	for i, wantTeamed := range []bool{true, false, true} {
		var m *MatchView
		state, m = f.playRound(0)
		if teamed := teamOf(m, a) == teamOf(m, b); teamed != wantTeamed {
			t.Fatalf("match %d: teamed = %v, want %v", i+1, teamed, wantTeamed)
		}
		wantPhase := domain.GroupSplit
		if !wantTeamed {
			wantPhase = domain.GroupTogether
		}
		if got := groupOf(state, g).Phase; got != wantPhase {
			t.Fatalf("after match %d: phase %s, want %s", i+1, got, wantPhase)
		}
	}
}

func TestFourGroupSplitsAfterWholeMatch(t *testing.T) {
	f := newFixture(t)
	state := f.open(2, 8)
	ids := []int64{state.Players[0].ID, state.Players[2].ID, state.Players[5].ID, state.Players[7].ID}
	g := f.newGroup(ids...)
	state, m := f.playRound(0)
	in := 0
	for _, id := range ids {
		if teamOf(m, id) != "" {
			in++
		}
	}
	if in != 4 {
		t.Fatalf("first match has %d of the group, want all 4", in)
	}
	if got := groupOf(state, g).Phase; got != domain.GroupSplit {
		t.Fatalf("phase %s, want SPLIT", got)
	}
	for _, id := range ids {
		if playerView(state, id).WaitingForGroup {
			t.Fatal("no one waits for the group while it is split")
		}
	}
}

func TestGroupMateWaitsWhileOtherPlays(t *testing.T) {
	f := newFixture(t)
	state := f.open(2, 9)
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	m := state.Courts[0].Match
	state = f.must(f.svc.Confirm(f.ctx, m.ID, false))
	var playing, waiting int64
	for _, p := range state.Players {
		switch {
		case p.Status == domain.PlayerPlaying && playing == 0:
			playing = p.ID
		case p.Status == domain.PlayerWaiting && waiting == 0:
			waiting = p.ID
		}
	}
	f.newGroup(playing, waiting)
	state, err := f.svc.Current(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range state.Players {
		if p.WaitingForGroup != (p.ID == waiting) {
			t.Fatalf("player %d: WaitingForGroup = %v", p.ID, p.WaitingForGroup)
		}
	}
	state = f.must(f.svc.Propose(f.ctx, state.Courts[1].ID))
	for _, mp := range state.Courts[1].Match.Players {
		if mp.SessionPlayerID == waiting {
			t.Fatal("proposed a player whose group mate is on court")
		}
	}
}

func TestSetPlayerGroupLimits(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, domain.MaxGroupSize+1)
	var ids []int64
	for i := 0; i < domain.MaxGroupSize; i++ {
		ids = append(ids, state.Players[i].ID)
	}
	g := f.newGroup(ids...)
	if _, err := f.svc.SetPlayerGroup(f.ctx, state.Players[domain.MaxGroupSize].ID, GroupChoice{ID: g}); !errors.Is(err, domain.ErrGroupFull) {
		t.Fatalf("member over the limit: want ErrGroupFull, got %v", err)
	}
	if _, err := f.svc.SetPlayerGroup(f.ctx, ids[0], GroupChoice{ID: g}); err != nil {
		t.Fatalf("re-saving a member's own group: %v", err)
	}
	if _, err := f.svc.SetPlayerGroup(f.ctx, ids[0], GroupChoice{ID: -1}); !errors.Is(err, domain.ErrInvalidGroup) {
		t.Fatalf("negative group: want ErrInvalidGroup, got %v", err)
	}
	if _, err := f.svc.SetPlayerGroup(f.ctx, ids[0], GroupChoice{ID: 999}); !errors.Is(err, domain.ErrInvalidGroup) {
		t.Fatalf("unknown group: want ErrInvalidGroup, got %v", err)
	}
	state = f.must(f.svc.SetPlayerGroup(f.ctx, ids[0], GroupChoice{}))
	if playerView(state, ids[0]).Group != 0 {
		t.Fatal("an empty choice should clear the group")
	}
}

func TestEmptyGroupDeleted(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, 4)
	a := state.Players[0].ID
	f.newGroup(a)
	state = f.must(f.svc.SetPlayerGroup(f.ctx, a, GroupChoice{}))
	if len(state.Groups) != 0 {
		t.Fatalf("groups = %+v, want none", state.Groups)
	}
}

func TestCheckInWithNewGroup(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, 0)
	sid := state.Session.ID
	x := f.player("X", domain.GenderMale, domain.LevelTB, false)
	y := f.player("Y", domain.GenderFemale, domain.LevelTB, false)
	state = f.must(f.svc.CheckIn(f.ctx, sid, x.ID, GroupChoice{New: true}))
	if len(state.Groups) != 1 || state.Groups[0].No != 1 || state.Groups[0].Phase != domain.GroupTogether {
		t.Fatalf("groups = %+v", state.Groups)
	}
	g := state.Groups[0].ID
	state = f.must(f.svc.CheckIn(f.ctx, sid, y.ID, GroupChoice{ID: g}))
	for _, p := range state.Players {
		if p.Group != int(g) {
			t.Fatalf("player %s group %d, want %d", p.Name, p.Group, g)
		}
	}
}

func TestCheckInIntoFullGroupFails(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, domain.MaxGroupSize)
	var ids []int64
	for _, p := range state.Players {
		ids = append(ids, p.ID)
	}
	g := f.newGroup(ids...)
	late := f.player("Late", domain.GenderMale, domain.LevelTB, false)
	if _, err := f.svc.CheckIn(f.ctx, state.Session.ID, late.ID, GroupChoice{ID: g}); !errors.Is(err, domain.ErrGroupFull) {
		t.Fatalf("want ErrGroupFull, got %v", err)
	}
	state, err := f.svc.Current(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Players) != domain.MaxGroupSize {
		t.Fatalf("players = %d, want %d (the late player must not be checked in)", len(state.Players), domain.MaxGroupSize)
	}
}

func TestSeedRaisesOldDefaultRepeatLookback(t *testing.T) {
	for _, tc := range []struct{ saved, want int }{{1, 3}, {2, 2}} {
		f := newFixture(t)
		s := domain.DefaultSettings()
		s.Rules.RepeatLookback = tc.saved
		if err := f.svc.UpdateSettings(f.ctx, s); err != nil {
			t.Fatal(err)
		}
		if err := f.store.Seed(f.ctx); err != nil {
			t.Fatal(err)
		}
		got, err := f.svc.Settings(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got.Rules.RepeatLookback != tc.want {
			t.Fatalf("saved %d: lookback = %d, want %d", tc.saved, got.Rules.RepeatLookback, tc.want)
		}
	}
}

// The match that started the split phase does not count as playing apart.
func TestEveryonePlayedSinceIgnoresTheMatchThatStartedThePhase(t *testing.T) {
	t0 := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	at := func(min int) *time.Time { x := t0.Add(time.Duration(min) * time.Minute); return &x }
	together := domain.Match{StartedAt: at(0), Players: []domain.MatchPlayer{{SessionPlayerID: 1}, {SessionPlayerID: 2}}}
	apart := domain.Match{StartedAt: at(15), Players: []domain.MatchPlayer{{SessionPlayerID: 1}}}
	if everyonePlayedSince([]int64{1, 2}, []domain.Match{together}, t0) {
		t.Fatal("the together match itself counted as a split match")
	}
	if everyonePlayedSince([]int64{1, 2}, []domain.Match{together, apart}, t0) {
		t.Fatal("2 has not played apart yet")
	}
	both := domain.Match{StartedAt: at(30), Players: []domain.MatchPlayer{{SessionPlayerID: 2}}}
	if !everyonePlayedSince([]int64{1, 2}, []domain.Match{together, apart, both}, t0) {
		t.Fatal("both played apart")
	}
}

// A member who went home (RESTING) no longer counts: a group of four with
// one gone acts as a group of three, a pair with one gone as no group.
func TestGroupFactsSkipRestingMembers(t *testing.T) {
	groups := []domain.SessionGroup{{ID: 1, Phase: domain.GroupTogether}, {ID: 2, Phase: domain.GroupSplit}}
	players := []domain.SessionPlayer{
		{ID: 1, Group: 1, Status: domain.PlayerWaiting},
		{ID: 2, Group: 1, Status: domain.PlayerPlaying},
		{ID: 3, Group: 1, Status: domain.PlayerWaiting},
		{ID: 4, Group: 1, Status: domain.PlayerResting},
		{ID: 5, Group: 2, Status: domain.PlayerWaiting},
		{ID: 6, Group: 2, Status: domain.PlayerResting},
	}
	facts := groupFactsOf(groups, players)
	if facts[1].size != 3 || facts[2].size != 1 {
		t.Fatalf("sizes %d and %d, want 3 and 1", facts[1].size, facts[2].size)
	}
}

// A group of five plays its together match four at a time: the fifth is
// free for the other court, and the group then splits.
func TestGroupOfFivePlaysFourTogether(t *testing.T) {
	f := newFixture(t)
	state := f.open(2, 9)
	var ids []int64
	for i := 0; i < 5; i++ {
		ids = append(ids, state.Players[i].ID)
	}
	g := f.newGroup(ids...)
	member := map[int64]bool{}
	for _, id := range ids {
		member[id] = true
	}
	inGroup := func(m *MatchView) int {
		n := 0
		for _, mp := range m.Players {
			if member[mp.SessionPlayerID] {
				n++
			}
		}
		return n
	}
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	first := state.Courts[0].Match
	if n := inGroup(first); n != 4 {
		t.Fatalf("first court: %d group members, want 4", n)
	}
	state = f.must(f.svc.Propose(f.ctx, state.Courts[1].ID))
	if n := inGroup(state.Courts[1].Match); n != 1 {
		t.Fatalf("second court: %d group members, want the fifth", n)
	}
	state = f.must(f.svc.Confirm(f.ctx, first.ID, false))
	for _, grp := range state.Groups {
		if grp.ID == g && grp.Phase != domain.GroupSplit {
			t.Fatalf("phase %s after four played together, want SPLIT", grp.Phase)
		}
	}
}

func TestMatchScoreAndHistory(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, 6)
	sessionID := state.Session.ID
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	draft := state.Courts[0].Match
	if _, err := f.svc.SetScore(f.ctx, draft.ID, &domain.MatchScore{A: 21, B: 15}); !errors.Is(err, domain.ErrMatchNotFinished) {
		t.Fatalf("score on draft: %v", err)
	}
	f.must(f.svc.Confirm(f.ctx, draft.ID, false))
	state = f.must(f.svc.Finish(f.ctx, draft.ID))

	records, err := f.svc.SessionMatches(f.ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].ID != draft.ID || len(records[0].Players) != 4 || records[0].Score != nil || records[0].CourtIndex != 1 {
		t.Fatalf("history after one match: %+v", records)
	}
	if _, err := f.svc.SetScore(f.ctx, draft.ID, &domain.MatchScore{A: 21, B: 21}); !errors.Is(err, domain.ErrInvalidScore) {
		t.Fatalf("tie score: %v", err)
	}
	res, err := f.svc.SetScore(f.ctx, draft.ID, &domain.MatchScore{A: 21, B: 15})
	rec := res.Match
	if err != nil || rec.Score == nil || *rec.Score != (domain.MatchScore{A: 21, B: 15}) {
		t.Fatalf("set score: %+v %v", rec, err)
	}

	var teamA domain.MatchRecordPlayer
	for _, p := range rec.Players {
		if p.Team == domain.TeamA {
			teamA = p
			break
		}
	}
	hist, err := f.svc.PlayerMatches(f.ctx, teamA.PlayerID)
	if err != nil || len(hist.Matches) != 1 || hist.Wins != 1 || hist.Losses != 0 {
		t.Fatalf("player history: %+v %v", hist, err)
	}

	// Ending the session drops the follow-up draft; scores stay editable.
	f.must(f.svc.End(f.ctx, sessionID))
	if records, _ = f.svc.SessionMatches(f.ctx, sessionID); len(records) != 1 {
		t.Fatalf("history after end: %d records", len(records))
	}
	if _, err := f.svc.SetScore(f.ctx, draft.ID, &domain.MatchScore{A: 10, B: 21}); err != nil {
		t.Fatal(err)
	}
	if hist, _ = f.svc.PlayerMatches(f.ctx, teamA.PlayerID); hist.Wins != 0 || hist.Losses != 1 {
		t.Fatalf("after edit: %+v", hist)
	}
	if res, err = f.svc.SetScore(f.ctx, draft.ID, nil); err != nil || res.Match.Score != nil || res.Suggestion != nil {
		t.Fatalf("clear score: %+v %v", res, err)
	}
	if hist, _ = f.svc.PlayerMatches(f.ctx, teamA.PlayerID); hist.Wins != 0 || hist.Losses != 0 || len(hist.Matches) != 1 {
		t.Fatalf("after clear: %+v", hist)
	}
	if _, err := f.svc.SetScore(f.ctx, 9999, nil); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown match: %v", err)
	}
}

func TestLevelSuggestionAfterScore(t *testing.T) {
	f := newFixture(t)
	state := f.open(1, 4) // four men at TB: expected margin 0
	state = f.must(f.svc.Propose(f.ctx, state.Courts[0].ID))
	matchID := state.Courts[0].Match.ID
	f.must(f.svc.Confirm(f.ctx, matchID, false))
	f.must(f.svc.Finish(f.ctx, matchID))

	res, err := f.svc.SetScore(f.ctx, matchID, &domain.MatchScore{A: 21, B: 15})
	if err != nil || res.Suggestion != nil {
		t.Fatalf("margin 6 must not suggest: %+v %v", res.Suggestion, err)
	}
	res, err = f.svc.SetScore(f.ctx, matchID, &domain.MatchScore{A: 9, B: 21})
	if err != nil || res.Suggestion == nil {
		t.Fatalf("margin 12 must suggest: %+v %v", res, err)
	}
	sg := res.Suggestion
	if sg.Better != domain.TeamB || sg.Deviation != 12 || len(sg.Changes) != 4 {
		t.Fatalf("suggestion: %+v", sg)
	}
	var up, down []LevelUpdate
	for _, c := range sg.Changes {
		want := domain.LevelTBMinus
		if c.Team == domain.TeamB {
			want = domain.LevelTBPlus
		}
		if c.From != domain.LevelTB || c.To != want {
			t.Fatalf("change %+v, want %s", c, want)
		}
		if c.Team == domain.TeamB {
			up = append(up, LevelUpdate{PlayerID: c.PlayerID, Level: c.To})
		} else {
			down = append(down, LevelUpdate{PlayerID: c.PlayerID, Level: c.To})
		}
	}

	// The host ticks one winner; only that player changes, at once in the session.
	players, err := f.svc.ChangeLevels(f.ctx, up[:1])
	if err != nil || len(players) != 1 || players[0].Level != domain.LevelTBPlus {
		t.Fatalf("change levels: %+v %v", players, err)
	}
	state = f.must(f.svc.Get(f.ctx, state.Session.ID))
	changed := 0
	for _, p := range state.Players {
		if p.Level == domain.LevelTBPlus {
			changed++
		}
	}
	if changed != 1 {
		t.Fatalf("%d players at TB+ in the session, want 1", changed)
	}
	// Re-assessed with the new level: TB+ team now expected to win by 2.
	if res, _ = f.svc.SetScore(f.ctx, matchID, &domain.MatchScore{A: 9, B: 21}); res.Suggestion == nil || res.Suggestion.Deviation != 10 {
		t.Fatalf("after change: %+v", res.Suggestion)
	}
	if _, err := f.svc.ChangeLevels(f.ctx, []LevelUpdate{{PlayerID: down[0].PlayerID, Level: "X"}}); !errors.Is(err, domain.ErrInvalidLevel) {
		t.Fatalf("invalid level: %v", err)
	}
	if _, err := f.svc.ChangeLevels(f.ctx, nil); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("empty change: %v", err)
	}
}
