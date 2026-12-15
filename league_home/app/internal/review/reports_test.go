package review

import (
	"strings"
	"testing"

	"leaguehome/internal/league"
	"leaguehome/internal/season"
	"leaguehome/internal/sleeper"
)

// rosterFixture is a two-team, two-week season with full lineups, worked
// out by hand. Lineup is QB, WR, FLEX (RB/WR/TE) plus bench.
//
//	week 1  A starts q1 10, w1 5, r1 8 = 23; bench q2 25
//	        best: q2 25 + w1 5 + r1 8 = 38 (q2 for q1)
//	        B starts q3 20, w2 10, r2 10 = 40, its best
//	week 2  (trade before it: A sends r1 to B for r2, $5 FAAB and a pick)
//	        A starts q1 15, w3 12, r2 2 = 29; bench w1 20
//	        best: q1 15 + w1 20 + w3 12 = 47 (w1 for r2 at FLEX), which
//	        would have beaten B's 40
//	        B starts q3 10, w2 10, r1 20 = 40, its best
//
// Draft: A bought q1 $10 and r1 $5 and kept w1 (league price $30, second
// season; Sleeper recorded $20). B bought q3 $30, w2 $10, r2 $1. A added
// q2 as a free agent in week 1 and claimed w3 for $7 in week 2.
func rosterFixture() (*season.Season, []season.Team) {
	pl := func(id, name, pos string) sleeper.Player {
		return sleeper.Player{PlayerID: id, FullName: name, FantasyPositions: []string{pos}}
	}
	s := &season.Season{
		Manifest: season.Manifest{Season: "2030", PlayoffWeekStart: 3, LastScoredWeek: 2, Weeks: []int{1, 2}},
		Players: map[string]sleeper.Player{
			"q1": pl("q1", "Quarter One", "QB"), "q2": pl("q2", "Quarter Two", "QB"), "q3": pl("q3", "Quarter Three", "QB"),
			"w1": pl("w1", "Wide One", "WR"), "w2": pl("w2", "Wide Two", "WR"), "w3": pl("w3", "Wide Three", "WR"),
			"r1": pl("r1", "Run One", "RB"), "r2": pl("r2", "Run Two", "RB"),
		},
		Keepers: map[string]season.Keeper{"w1": {PlayerID: "w1", LeaguePrice: 30, SleeperAmount: 20, KeepCount: 2}},
	}
	s.League.RosterPositions = []string{"QB", "WR", "FLEX", "BN", "BN"}
	s.League.Settings.WaiverBudget = 100
	mu := func(roster int, starters []string, pts map[string]float64) sleeper.Matchup {
		m := sleeper.Matchup{RosterID: roster, MatchupID: 1, Starters: starters, PlayersPoints: pts}
		for _, p := range starters {
			m.StartersPoints = append(m.StartersPoints, pts[p])
			m.Points += pts[p]
		}
		for p := range pts {
			m.Players = append(m.Players, p)
		}
		return m
	}
	s.Matchups = map[int][]sleeper.Matchup{
		1: {
			mu(1, []string{"q1", "w1", "r1"}, map[string]float64{"q1": 10, "q2": 25, "w1": 5, "r1": 8}),
			mu(2, []string{"q3", "w2", "r2"}, map[string]float64{"q3": 20, "w2": 10, "r2": 10}),
		},
		2: {
			mu(1, []string{"q1", "w3", "r2"}, map[string]float64{"q1": 15, "w3": 12, "r2": 2, "w1": 20}),
			mu(2, []string{"q3", "w2", "r1"}, map[string]float64{"q3": 10, "w2": 10, "r1": 20}),
		},
	}
	pick := func(roster int, player string, price string, keeper bool) sleeper.DraftPick {
		p := sleeper.DraftPick{RosterID: roster, PlayerID: player, IsKeeper: keeper}
		p.Metadata.Amount = price
		return p
	}
	s.Picks = []sleeper.DraftPick{
		pick(1, "q1", "10", false), pick(1, "w1", "20", true), pick(1, "r1", "5", false),
		pick(2, "q3", "30", false), pick(2, "w2", "10", false), pick(2, "r2", "1", false),
	}
	s.Transactions = map[int][]sleeper.Transaction{
		1: {{Type: "free_agent", Status: "complete", Leg: 1, Adds: map[string]int{"q2": 1}, Created: 1}},
		2: {
			{Type: "waiver", Status: "complete", Leg: 2, Adds: map[string]int{"w3": 1}, Created: 2,
				Settings: &sleeper.TransactionSettings{WaiverBid: 7}},
			{Type: "waiver", Status: "failed", Leg: 2, Adds: map[string]int{"w3": 2}, Created: 2,
				Settings: &sleeper.TransactionSettings{WaiverBid: 5}},
			{Type: "trade", Status: "complete", Leg: 2, RosterIDs: []int{1, 2}, Created: 3,
				Adds:         map[string]int{"r2": 1, "r1": 2},
				DraftPicks:   []sleeper.TradedPick{{Season: "2031", Round: 2, RosterID: 1, OwnerID: 2}},
				WaiverBudget: []sleeper.TradedBudget{{Sender: 1, Receiver: 2, Amount: 5}}},
		},
	}
	for i, u := range []string{"ua", "ub"} {
		s.Rosters = append(s.Rosters, sleeper.Roster{RosterID: i + 1, OwnerID: u})
		s.Users = append(s.Users, sleeper.User{UserID: u, DisplayName: u})
	}
	return s, s.Teams([]league.Manager{
		{Name: "Alice A", Sleeper: []league.SleeperAccount{{UserID: "ua"}}},
		{Name: "Bob B", Sleeper: []league.SleeperAccount{{UserID: "ub"}}},
	})
}

func TestStintsEndAtNextAcquisition(t *testing.T) {
	s, _ := rosterFixture()
	got := map[string]Stint{}
	for _, x := range stints(s) {
		got[x.PlayerID+"/"+x.How] = x
	}
	if r1 := got["r1/draft"]; r1.RosterID != 1 || r1.From != 1 || r1.To != 2 {
		t.Errorf("r1's draft stint should end at the week 2 trade: %+v", r1)
	}
	if r1 := got["r1/trade"]; r1.RosterID != 2 || r1.From != 2 || r1.To != 0 {
		t.Errorf("r1's trade stint: %+v", r1)
	}
	if w3 := got["w3/waiver"]; w3.RosterID != 1 || w3.Bid != 7 {
		t.Errorf("failed claim must not create a stint; w3: %+v", w3)
	}
}

func TestLineups(t *testing.T) {
	s, teams := rosterFixture()
	rep := Lineups(s, teams)
	got := byOwner(rep.Rows, func(r LineupRow) string { return r.Team.Owner() })

	a := got["Alice A"]
	if a.Actual != 52 || a.Optimal != 85 || a.Bench != 33 || a.PerfectWeeks != 0 || a.CostlyLosses != 1 {
		t.Errorf("Alice: %+v", a)
	}
	if b := got["Bob B"]; b.Bench != 0 || b.PerfectWeeks != 2 || b.Efficiency != 1 {
		t.Errorf("Bob: %+v", b)
	}
	if rep.Rows[0].Team.Owner() != "Bob B" {
		t.Errorf("most efficient first; got %s", rep.Rows[0].Team.Owner())
	}
	// Week 2 cost 18 and flipped the result; week 1 cost 15 and did not.
	if len(rep.Costliest) != 2 {
		t.Fatalf("costliest: %+v", rep.Costliest)
	}
	w2, w1 := rep.Costliest[0], rep.Costliest[1]
	if w2.Week != 2 || w2.Cost != 18 || !w2.FlippedResult || w2.Benched != "Wide One" || w2.Started != "Run Two" {
		t.Errorf("week 2 benching: %+v", w2)
	}
	// q2 can only replace a quarterback, never the wide receiver or back.
	if w1.Week != 1 || w1.Cost != 15 || w1.FlippedResult || w1.Benched != "Quarter Two" || w1.Started != "Quarter One" {
		t.Errorf("week 1 benching: %+v", w1)
	}
}

func TestDraft(t *testing.T) {
	s, teams := rosterFixture()
	rep := Draft(s, teams)
	if !rep.KeeperPricesFromLedger {
		t.Error("keeper prices should come from keepers.json")
	}
	got := byOwner(rep.Picks, func(p DraftPick) string { return p.PlayerID })
	if w1 := got["w1"]; w1.Price != 30 || w1.KeepCount != 2 || !w1.Keeper || w1.Points != 5 {
		t.Errorf("keeper w1 should cost the league price, not Sleeper's: %+v", w1)
	}
	if r1 := got["r1"]; r1.Points != 8 {
		t.Errorf("r1 counts for A only until traded: %+v", r1)
	}
	if r2 := got["r2"]; r2.Points != 10 {
		t.Errorf("r2 counts for B only until traded: %+v", r2)
	}
	if q1 := got["q1"]; q1.Points != 25 {
		t.Errorf("q1: %+v", q1)
	}
	// The line is fit on the five auctioned players; surpluses of those
	// five sum to zero under least squares.
	var sum float64
	for _, p := range rep.Picks {
		if !p.Keeper {
			sum += p.Surplus
		}
	}
	if sum > 0.05 || sum < -0.05 {
		t.Errorf("auctioned surpluses sum to %v, want ~0", sum)
	}
	if len(rep.Keepers) != 1 || len(rep.Teams) != 2 {
		t.Errorf("keepers %d teams %d", len(rep.Keepers), len(rep.Teams))
	}
	a := byOwner(rep.Teams, func(d DraftTeam) string { return d.Team.Owner() })["Alice A"]
	if a.Spent != 45 || a.Keepers != 1 || a.Points != 38 {
		t.Errorf("Alice's auction: %+v", a)
	}
}

func TestMoves(t *testing.T) {
	s, teams := rosterFixture()
	rep := Moves(s, teams)
	a := byOwner(rep.Teams, func(m MovesTeam) string { return m.Team.Owner() })["Alice A"]
	if a.Adds != 2 || a.FAABSpent != 7 || a.PickupPoints != 12 || a.Trades != 1 {
		t.Errorf("Alice's moves: %+v", a)
	}
	if rep.FreeAgents != 1 || len(rep.BestValue) != 1 || rep.BestValue[0].Player != "Wide Three" {
		t.Errorf("free agents %d best value %+v", rep.FreeAgents, rep.BestValue)
	}
	if len(rep.Trades) != 1 {
		t.Fatalf("trades: %+v", rep.Trades)
	}
	sides := byOwner(rep.Trades[0].Sides, func(x TradeSide) string { return x.Team.Owner() })
	if b := sides["Bob B"]; b.Points != 20 || !b.Advanced || b.FAAB != 5 || len(b.Picks) != 1 || !strings.Contains(b.Picks[0], "2031 round 2") {
		t.Errorf("Bob's side: %+v", b)
	}
	if a := sides["Alice A"]; a.Points != 2 || a.Advanced {
		t.Errorf("Alice's side: %+v", a)
	}
}

func TestWeekly(t *testing.T) {
	s, teams := rosterFixture()
	rep := Weekly(s, teams)
	if len(rep.Weeks) != 2 || rep.Weeks[0].High.Points != 40 || rep.Weeks[0].Low.Points != 23 {
		t.Errorf("weeks: %+v", rep.Weeks)
	}
	if c := rep.Closest[0]; c.Week != 2 || c.Margin != 11 || c.Winner.Owner() != "Bob B" {
		t.Errorf("closest: %+v", c)
	}
	if rep.HighLoss.LoserPts != 29 || rep.Blowouts[0].Margin != 17 {
		t.Errorf("high loss %+v blowout %+v", rep.HighLoss, rep.Blowouts[0])
	}
	if len(rep.WeeklyHighs) != 1 || rep.WeeklyHighs[0].Count != 2 {
		t.Errorf("weekly highs: %+v", rep.WeeklyHighs)
	}
}
