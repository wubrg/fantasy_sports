// Package season archives one Sleeper season of the league to disk and loads
// it back, so season reviews are computed from a fixed record rather than
// from whatever Sleeper happens to return on the day they are run.
//
// A snapshot is a directory of Sleeper's own JSON, re-indented but otherwise
// untouched, so a later report can use fields this package does not decode
// yet without pulling again:
//
//	<root>/<season>/
//	  manifest.json        what was pulled, from which league, and when
//	  league.json          league settings
//	  users.json           league members
//	  rosters.json         rosters and Sleeper's own records
//	  winners_bracket.json playoff bracket
//	  losers_bracket.json  toilet bowl bracket
//	  drafts.json          the season's drafts
//	  draft_picks.json     every pick of the season's draft, keepers included
//	  matchups/NN.json     each scored week's matchups, bench included
//	  transactions/NN.json each scored week's waivers, adds and trades
//	  players.json         the player dictionary, cut to players seen above
//	  keepers.json         keeper prices under league rules (see Keeper)
package season

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"leaguehome/internal/league"
	"leaguehome/internal/sleeper"
)

// DirFromRoot is where snapshots live inside a checkout of the repo.
const DirFromRoot = "leagues/hit_or_miss/seasons"

// Manifest records what a snapshot holds.
type Manifest struct {
	LeagueID         string    `json:"league_id"`
	Season           string    `json:"season"`
	Status           string    `json:"status"`
	PulledAt         time.Time `json:"pulled_at"`
	PlayoffWeekStart int       `json:"playoff_week_start"`
	LastScoredWeek   int       `json:"last_scored_week"`
	Weeks            []int     `json:"weeks"`
	DraftID          string    `json:"draft_id,omitempty"`
}

// Season is a loaded snapshot.
type Season struct {
	Dir          string
	Manifest     Manifest
	League       sleeper.League
	Users        []sleeper.User
	Rosters      []sleeper.Roster
	Matchups     map[int][]sleeper.Matchup
	Transactions map[int][]sleeper.Transaction
	Picks        []sleeper.DraftPick
	Players      map[string]sleeper.Player
	// Keepers holds league keeper prices, keyed by player ID. Nil when the
	// snapshot has no keepers.json.
	Keepers map[string]Keeper
}

// Team is one roster joined to the person who owns it.
type Team struct {
	RosterID int
	OwnerID  string
	// Name is the team's Sleeper name when the snapshot was pulled. Teams
	// rename often, so it is a label, never an identity.
	Name    string
	Handle  string
	Manager league.Manager
	// Known is false when the owner is not in managers.json; Owner then
	// falls back to the Sleeper handle.
	Known bool
}

// Owner names the person who owns the team.
func (t Team) Owner() string {
	if t.Known {
		return t.Manager.Name
	}
	if t.Handle != "" {
		return t.Handle
	}
	return fmt.Sprintf("roster %d", t.RosterID)
}

// RegularSeasonWeeks lists the scored weeks before the playoffs.
func (s *Season) RegularSeasonWeeks() []int {
	var weeks []int
	for _, w := range s.Manifest.Weeks {
		if s.Manifest.PlayoffWeekStart == 0 || w < s.Manifest.PlayoffWeekStart {
			weeks = append(weeks, w)
		}
	}
	return weeks
}

// RegularSeasonComplete reports whether every regular season week is scored.
func (s *Season) RegularSeasonComplete() bool {
	return s.Manifest.PlayoffWeekStart > 0 && s.Manifest.LastScoredWeek >= s.Manifest.PlayoffWeekStart-1
}

// Teams joins every roster to its owner, ordered by roster ID.
func (s *Season) Teams(ms []league.Manager) []Team {
	users := map[string]sleeper.User{}
	for _, u := range s.Users {
		users[u.UserID] = u
	}
	teams := make([]Team, 0, len(s.Rosters))
	for _, r := range s.Rosters {
		u := users[r.OwnerID]
		t := Team{RosterID: r.RosterID, OwnerID: r.OwnerID, Name: u.TeamName(), Handle: u.DisplayName}
		t.Manager, t.Known = league.BySleeperUser(ms, r.OwnerID)
		teams = append(teams, t)
	}
	sort.Slice(teams, func(i, j int) bool { return teams[i].RosterID < teams[j].RosterID })
	return teams
}

// Load reads a snapshot directory written by Pull.
func Load(dir string) (*Season, error) {
	s := &Season{
		Dir:          dir,
		Matchups:     map[int][]sleeper.Matchup{},
		Transactions: map[int][]sleeper.Transaction{},
	}
	for _, f := range []struct {
		name string
		into any
	}{
		{"manifest.json", &s.Manifest},
		{"league.json", &s.League},
		{"users.json", &s.Users},
		{"rosters.json", &s.Rosters},
		{"draft_picks.json", &s.Picks},
		{"players.json", &s.Players},
	} {
		if err := readJSON(filepath.Join(dir, f.name), f.into); err != nil {
			return nil, err
		}
	}
	if raw, err := os.ReadFile(filepath.Join(dir, KeepersFile)); err == nil {
		var ks []Keeper
		if err := json.Unmarshal(raw, &ks); err != nil {
			return nil, fmt.Errorf("season: parsing %s: %w", KeepersFile, err)
		}
		s.Keepers = map[string]Keeper{}
		for _, k := range ks {
			s.Keepers[k.PlayerID] = k
		}
	}
	for _, w := range s.Manifest.Weeks {
		var ms []sleeper.Matchup
		if err := readJSON(filepath.Join(dir, weekFile("matchups", w)), &ms); err != nil {
			return nil, err
		}
		s.Matchups[w] = ms
		var ts []sleeper.Transaction
		if err := readJSON(filepath.Join(dir, weekFile("transactions", w)), &ts); err != nil {
			return nil, err
		}
		s.Transactions[w] = ts
	}
	return s, nil
}

func readJSON(path string, into any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("season: %w (run `leaguectl pull` to create the snapshot)", err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("season: parsing %s: %w", path, err)
	}
	return nil
}

func weekFile(kind string, week int) string {
	return filepath.Join(kind, fmt.Sprintf("%02d.json", week))
}

// Root resolves the directory holding every season's snapshot: flagValue
// when given, otherwise DirFromRoot inside the checkout containing the
// working directory, so the command works from anywhere in the repo.
func Root(flagValue string) (string, error) {
	if flagValue != "" {
		return filepath.Abs(flagValue)
	}
	root, err := RepoRoot()
	if err != nil {
		return "", fmt.Errorf("%w; pass -root to say where snapshots live", err)
	}
	return filepath.Join(root, DirFromRoot), nil
}

// RepoRoot walks up from the working directory to the checkout's root.
func RepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("season: not inside the repo")
		}
		dir = parent
	}
}

// Latest returns the most recent season with a snapshot under root.
func Latest(root string) (string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", fmt.Errorf("season: no snapshots under %s (run `leaguectl pull`): %w", root, err)
	}
	latest := ""
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, e.Name(), "manifest.json")); err == nil && e.Name() > latest {
			latest = e.Name()
		}
	}
	if latest == "" {
		return "", fmt.Errorf("season: no snapshots under %s (run `leaguectl pull`)", root)
	}
	return latest, nil
}

// PlayerName names a player from the snapshot's dictionary. Team defenses
// have no full name, only a city and nickname.
func (s *Season) PlayerName(id string) string {
	p, ok := s.Players[id]
	switch {
	case !ok:
		return id
	case p.FullName != "":
		return p.FullName
	case p.FirstName != "" || p.LastName != "":
		return strings.TrimSpace(p.FirstName + " " + p.LastName)
	}
	return id
}

// Positions lists the lineup positions a player is eligible for.
func (s *Season) Positions(id string) []string {
	p := s.Players[id]
	if len(p.FantasyPositions) > 0 {
		return p.FantasyPositions
	}
	if p.Position != "" {
		return []string{p.Position}
	}
	return nil
}

// Keeper is one keeper the season's draft seated, priced under league
// rules. Sleeper does not apply Hit or Miss's escalating keeper ladder, so
// the price comes from the draft room's keeper ledger (internal/draft),
// computed at pull time and saved as keepers.json.
type Keeper struct {
	PlayerID      string `json:"player_id"`
	OwnerID       string `json:"owner_id"`
	Name          string `json:"name"`
	Position      string `json:"position"`
	KeepCount     int    `json:"keep_count"`
	LeaguePrice   int    `json:"league_price"`
	SleeperAmount int    `json:"sleeper_amount"`
}

// KeepersFile is the snapshot file holding the season's keeper prices.
const KeepersFile = "keepers.json"

// WriteKeepers saves the season's keeper prices into a snapshot.
func WriteKeepers(dir string, ks []Keeper) error {
	sort.Slice(ks, func(i, j int) bool { return ks[i].PlayerID < ks[j].PlayerID })
	b, err := json.Marshal(ks)
	if err != nil {
		return err
	}
	return writeIndented(filepath.Join(dir, KeepersFile), b)
}
