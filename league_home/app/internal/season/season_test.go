package season

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"leaguehome/internal/league"
	"leaguehome/internal/sleeper"
)

func fakeSleeper(t *testing.T) *sleeper.Client {
	t.Helper()
	routes := map[string]string{
		"/league/L1": `{"league_id":"L1","name":"Test","season":"2030","status":"in_season",
			"settings":{"playoff_week_start":3,"last_scored_leg":2,"league_average_match":1}}`,
		"/league/L1/users":           `[{"user_id":"u1","display_name":"alpha","metadata":{"team_name":"Alphas"}},{"user_id":"u2","display_name":"beta","metadata":{}}]`,
		"/league/L1/rosters":         `[{"roster_id":2,"owner_id":"u2","players":["p2"]},{"roster_id":1,"owner_id":"u1","players":["p1"]}]`,
		"/league/L1/winners_bracket": `[]`,
		"/league/L1/losers_bracket":  `[]`,
		"/league/L1/drafts":          `[{"draft_id":"D1","type":"auction","status":"complete"}]`,
		"/draft/D1/picks":            `[{"player_id":"p3","picked_by":"u1","roster_id":1,"is_keeper":true,"metadata":{"amount":"15"}}]`,
		"/league/L1/matchups/1": `[{"roster_id":1,"matchup_id":1,"points":100,"starters":["p1"],"players":["p1","p4"],"players_points":{"p1":100,"p4":3}},
			{"roster_id":2,"matchup_id":1,"points":90,"players":["p2"]}]`,
		"/league/L1/matchups/2":     `[{"roster_id":1,"matchup_id":1,"points":80},{"roster_id":2,"matchup_id":1,"points":85}]`,
		"/league/L1/transactions/1": `[{"transaction_id":"t1","type":"waiver","status":"complete","leg":1,"adds":{"p5":1},"settings":{"waiver_bid":7}}]`,
		"/league/L1/transactions/2": `[]`,
		"/players/nfl": `{"p1":{"player_id":"p1","full_name":"One","position":"QB"},"p2":{"player_id":"p2","position":"RB"},
			"p3":{"player_id":"p3","position":"WR"},"p4":{"player_id":"p4","position":"TE"},"p5":{"player_id":"p5","position":"WR"},
			"p9":{"player_id":"p9","position":"K"}}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.Path]
		if !ok {
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c := sleeper.New()
	c.BaseURL = srv.URL
	return c
}

func TestPullThenLoad(t *testing.T) {
	root := t.TempDir()
	when := time.Date(2030, 12, 20, 12, 0, 0, 0, time.UTC)
	dir, m, err := Pull(fakeSleeper(t), "L1", root, when)
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(root, "2030") || m.Season != "2030" || m.DraftID != "D1" || len(m.Weeks) != 2 {
		t.Fatalf("dir %s manifest %+v", dir, m)
	}

	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Manifest.PulledAt.Equal(when) || s.League.Settings.LeagueAverageMatch != 1 {
		t.Errorf("manifest/league not round-tripped: %+v %+v", s.Manifest, s.League.Settings)
	}
	if got := s.Matchups[1][0]; got.PlayersPoints["p4"] != 3 || len(got.Starters) != 1 {
		t.Errorf("bench detail lost: %+v", got)
	}
	if len(s.Transactions[1]) != 1 || s.Transactions[1][0].Bid() != 7 {
		t.Errorf("transactions: %+v", s.Transactions)
	}
	if len(s.Picks) != 1 || !s.Picks[0].IsKeeper || s.Picks[0].Metadata.Dollars() != 15 {
		t.Errorf("picks: %+v", s.Picks)
	}
	// Players are cut to those the snapshot mentions: rostered (p1, p2),
	// drafted (p3), benched (p4), added (p5) — but not p9.
	if len(s.Players) != 5 || s.Players["p9"].PlayerID != "" || s.Players["p4"].Position != "TE" {
		t.Errorf("players subset: %+v", s.Players)
	}
	if w := s.RegularSeasonWeeks(); len(w) != 2 || !s.RegularSeasonComplete() {
		t.Errorf("regular season weeks %v complete %v", w, s.RegularSeasonComplete())
	}

	teams := s.Teams([]league.Manager{{Name: "Alpha Person", Sleeper: []league.SleeperAccount{{UserID: "u1"}}}})
	if teams[0].RosterID != 1 || teams[0].Owner() != "Alpha Person" || teams[0].Name != "Alphas" {
		t.Errorf("team 1: %+v", teams[0])
	}
	if teams[1].Known || teams[1].Owner() != "beta" || teams[1].Name != "beta" {
		t.Errorf("unknown owner should fall back to the handle: %+v", teams[1])
	}

	if s.Keepers != nil {
		t.Errorf("no keepers.json should mean nil Keepers, got %+v", s.Keepers)
	}
	if err := WriteKeepers(dir, []Keeper{{PlayerID: "p3", LeaguePrice: 15, SleeperAmount: 10, KeepCount: 2}}); err != nil {
		t.Fatal(err)
	}
	if s, err = Load(dir); err != nil {
		t.Fatal(err)
	}
	if k := s.Keepers["p3"]; k.LeaguePrice != 15 || k.KeepCount != 2 {
		t.Errorf("keepers not round-tripped: %+v", s.Keepers)
	}
	if got := s.PlayerName("p1"); got != "One" {
		t.Errorf("PlayerName = %q", got)
	}

	if latest, err := Latest(root); err != nil || latest != "2030" {
		t.Errorf("Latest = %q, %v", latest, err)
	}
}

func TestLoadMissingSnapshotSaysHowToFix(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "2031"))
	if err == nil || !strings.Contains(err.Error(), "leaguectl pull") {
		t.Errorf("error %v should point at leaguectl pull", err)
	}
}
