package review

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"leaguehome/internal/league"
	"leaguehome/internal/season"
	"leaguehome/internal/sleeper"
)

// fixture builds a four-team, two-week regular season (playoffs from week
// 3) with the median game on. Week by week:
//
//	week 1: A 100 v B 90,  C 80 v D 70    median 85
//	week 2: A 60  v C 50,  B 120 v D 110  median 85
//
// So A wins both head-to-heads, but week 2's win came on a score below the
// median; D loses both, and week 2's loss came on a score above it.
func fixture() (*season.Season, []season.Team) {
	m := func(roster, match int, pts float64) sleeper.Matchup {
		return sleeper.Matchup{RosterID: roster, MatchupID: match, Points: pts}
	}
	s := &season.Season{
		Manifest: season.Manifest{Season: "2030", PlayoffWeekStart: 3, LastScoredWeek: 2, Weeks: []int{1, 2}},
		Matchups: map[int][]sleeper.Matchup{
			1: {m(1, 1, 100), m(2, 1, 90), m(3, 2, 80), m(4, 2, 70)},
			2: {m(1, 1, 60), m(3, 1, 50), m(2, 2, 120), m(4, 2, 110)},
		},
	}
	s.League.Name = "Test League"
	s.League.Settings.LeagueAverageMatch = 1
	s.League.Settings.PlayoffTeams = 2
	for i, u := range []string{"ua", "ub", "uc", "ud"} {
		r := sleeper.Roster{RosterID: i + 1, OwnerID: u}
		s.Rosters = append(s.Rosters, r)
		user := sleeper.User{UserID: u, DisplayName: strings.ToUpper(u)}
		user.Metadata.TeamName = "Team " + strings.ToUpper(u[1:])
		s.Users = append(s.Users, user)
	}
	ms := []league.Manager{
		{ID: "a", Name: "Alice A", Sleeper: []league.SleeperAccount{{UserID: "ua"}}},
		{ID: "b", Name: "Bob B", Sleeper: []league.SleeperAccount{{UserID: "ub"}}},
		{ID: "c", Name: "Cat C", Sleeper: []league.SleeperAccount{{UserID: "uc"}}},
		{ID: "d", Name: "Dan D", Sleeper: []league.SleeperAccount{{UserID: "ud"}}},
	}
	return s, s.Teams(ms)
}

func byOwner[T any](rows []T, owner func(T) string) map[string]T {
	out := map[string]T{}
	for _, r := range rows {
		out[owner(r)] = r
	}
	return out
}

func TestStandingsCountMedianGame(t *testing.T) {
	s, teams := fixture()
	st := Standings(s, teams)
	got := byOwner(st, func(x Standing) string { return x.Team.Owner() })

	a := got["Alice A"]
	if a.H2H != (Record{2, 0, 0}) || a.Median != (Record{1, 1, 0}) || a.Record != (Record{3, 1, 0}) {
		t.Errorf("Alice: h2h %v median %v record %v", a.H2H, a.Median, a.Record)
	}
	if a.PointsFor != 160 || a.PointsAgainst != 140 {
		t.Errorf("Alice: PF %v PA %v", a.PointsFor, a.PointsAgainst)
	}
	// B is 1-1 head-to-head and 2-0 against the median: 3-1, level with A
	// on wins, and ahead on the points tiebreak (210 to 160).
	if st[0].Team.Owner() != "Bob B" || st[1].Team.Owner() != "Alice A" {
		t.Errorf("order: %s, %s; want Bob B then Alice A on points", st[0].Team.Owner(), st[1].Team.Owner())
	}
	if d := got["Dan D"]; d.Record != (Record{1, 3, 0}) {
		t.Errorf("Dan: record %v, want 1-3", d.Record)
	}
}

func TestStandingsWithoutMedianGame(t *testing.T) {
	s, teams := fixture()
	s.League.Settings.LeagueAverageMatch = 0
	for _, st := range Standings(s, teams) {
		if st.Record != st.H2H {
			t.Errorf("%s: record %v should equal h2h %v when the median game is off", st.Team.Owner(), st.Record, st.H2H)
		}
	}
}

func TestVerifyFlagsMismatch(t *testing.T) {
	s, teams := fixture()
	// Sleeper's numbers for A, right and wrong.
	s.Rosters[0].Settings.Wins, s.Rosters[0].Settings.Losses = 3, 1
	s.Rosters[0].Settings.FPts, s.Rosters[0].Settings.FPtsAgainst = 160, 140
	problems := Verify(s, Standings(s, teams))
	for _, p := range problems {
		if strings.HasPrefix(p, "Alice A") {
			t.Errorf("Alice matches Sleeper but was flagged: %s", p)
		}
	}
	if len(problems) == 0 {
		t.Error("the other rosters carry zeroed records and should be flagged")
	}
}

func TestAwards(t *testing.T) {
	s, teams := fixture()
	got := byOwner(Awards(s, teams), func(a Award) string { return a.Key })

	check := func(key, owner string, value float64) {
		t.Helper()
		a := got[key]
		if len(a.Winners) != 1 || a.Winners[0].Team.Owner() != owner || a.Winners[0].Value != value {
			t.Errorf("%s: winners %+v, want %s at %v", key, a.Winners, owner, value)
		}
	}
	check("points-farmer", "Bob B", 210)
	check("taco", "Cat C", 130)
	check("lady-luck", "Bob B", 210) // A's 100 + D's 110; Dan faced 80 + 120
	check("strong-man", "Bob B", 120)
	check("eli", "Cat C", 50)

	sm := got["strong-man"]
	if w := sm.Winners[0]; w.Week != 2 || w.Opponent == nil || w.Opponent.Owner() != "Dan D" {
		t.Errorf("strong man detail: week %d opponent %+v", w.Week, w.Opponent)
	}
	// Runner-up is the best game by anyone but the winner: Dan's 110.
	if sm.RunnerUp == nil || sm.RunnerUp.Team.Owner() != "Dan D" || sm.RunnerUp.Value != 110 {
		t.Errorf("strong man runner-up: %+v", sm.RunnerUp)
	}
}

func TestAwardsTieNamesEveryWinner(t *testing.T) {
	s, teams := fixture()
	s.Matchups[1][0].Points = 120 // A's week 1 now equals B's 120
	sm := byOwner(Awards(s, teams), func(a Award) string { return a.Key })["strong-man"]
	if len(sm.Winners) != 2 {
		t.Fatalf("tied strong man: winners %+v, want two", sm.Winners)
	}
	if sm.RunnerUp == nil || sm.RunnerUp.Value != 110 {
		t.Errorf("runner-up after a tie: %+v", sm.RunnerUp)
	}
}

func TestLuck(t *testing.T) {
	s, teams := fixture()
	rows := Luck(s, teams)
	got := byOwner(rows, func(r LuckRow) string { return r.Team.Owner() })

	// A: week 1 beats all three (100 > 90, 80, 70); week 2 beats only C
	// (60 > 50). All-play 4-2, so 2/3 of 2 games = 1.33 expected wins;
	// won both, so +0.67.
	a := got["Alice A"]
	if a.AllPlay != (Record{4, 2, 0}) || math.Abs(a.Expected-4.0/3) > 1e-9 || math.Abs(a.Luck-2.0/3) > 1e-9 {
		t.Errorf("Alice: all-play %v expected %v luck %v", a.AllPlay, a.Expected, a.Luck)
	}
	if a.LuckyWins != 1 || a.UnluckyLosses != 0 {
		t.Errorf("Alice: lucky %d unlucky %d, want 1, 0", a.LuckyWins, a.UnluckyLosses)
	}
	// D: week 2's 110 is above the 85 median but lost to B's 120.
	if d := got["Dan D"]; d.UnluckyLosses != 1 || d.Luck >= 0 {
		t.Errorf("Dan: unlucky %d luck %v", d.UnluckyLosses, d.Luck)
	}
	// Opponent rank: A faced B (rank 2) in week 1 and C (rank 4) in week 2.
	if a.AvgOppRank != 3 {
		t.Errorf("Alice: avg opponent rank %v, want 3", a.AvgOppRank)
	}
	if rows[0].Team.Owner() != "Alice A" {
		t.Errorf("luckiest = %s, want Alice A", rows[0].Team.Owner())
	}
	// Luck sums to zero across a league: every all-play win is someone's loss.
	var sum float64
	for _, r := range rows {
		sum += r.Luck
	}
	if math.Abs(sum) > 1e-9 {
		t.Errorf("luck sums to %v, want 0", sum)
	}
}

func TestBuildRefusesUnfinishedRegularSeason(t *testing.T) {
	s, teams := fixture()
	s.Manifest.PlayoffWeekStart = 4 // regular season now runs through week 3
	if _, err := Build(s, teams); err == nil {
		t.Error("Build accepted a regular season missing week 3")
	}
}

// TestRepoTemplateRenders renders the real year in review template, so an
// edit to it that references a field or helper that does not exist fails
// here rather than on recap night.
func TestRepoTemplateRenders(t *testing.T) {
	root, err := season.RepoRoot()
	if err != nil {
		t.Skip("not in a checkout")
	}
	text, err := os.ReadFile(filepath.Join(root, TemplateFromRoot))
	if err != nil {
		t.Fatal(err)
	}
	s, teams := fixture()
	r, err := Build(s, teams)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Render(&buf, string(text), r); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"# Test League: 2030 Year in Review", "| Points Farmer |", "Bob B", "Alice A was the principal beneficiary", "No trades were completed"} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered recap missing %q", want)
		}
	}
	if strings.Contains(out, "<no value>") {
		t.Error("rendered recap contains <no value>")
	}

	// The roster fixture exercises the sections the first one leaves
	// empty: lineups, keepers, pickups, and a trade.
	s, teams = rosterFixture()
	s.League.Name = "Roster League"
	s.League.Settings.PlayoffTeams = 1
	if r, err = Build(s, teams); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := Render(&buf, string(text), r); err != nil {
		t.Fatal(err)
	}
	out = buf.String()
	for _, want := range []string{"| 2 | Alice A | 18.00 | Wide One (20.00) | Run Two (2.00) | Yes |", "| Wide One | WR | Alice A | 2nd | $30 |",
		"The league completed 1 trade before", "2031 round 2 pick", "$5 FAAB", "the advantage in this trade"} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered roster recap missing %q", want)
		}
	}
	if strings.Contains(out, "<no value>") {
		t.Error("rendered roster recap contains <no value>")
	}
}
