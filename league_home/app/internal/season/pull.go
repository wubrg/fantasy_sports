package season

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"leaguehome/internal/sleeper"
)

// Pull archives leagueID's season under root/<season> and returns the
// snapshot's directory and manifest. It takes every week Sleeper has scored,
// so pulling again later in the season, or after the playoffs, extends the
// same snapshot. Files are overwritten in place.
func Pull(c *sleeper.Client, leagueID, root string, now time.Time) (string, Manifest, error) {
	raw := map[string][]byte{}
	fetch := func(file, path string) error {
		b, err := c.Raw(path)
		if err != nil {
			return err
		}
		raw[file] = b
		return nil
	}

	if err := fetch("league.json", "/league/"+leagueID); err != nil {
		return "", Manifest{}, err
	}
	var lg sleeper.League
	if err := json.Unmarshal(raw["league.json"], &lg); err != nil {
		return "", Manifest{}, fmt.Errorf("season: parsing league: %w", err)
	}
	if lg.Season == "" {
		return "", Manifest{}, fmt.Errorf("season: league %s has no season", leagueID)
	}

	m := Manifest{
		LeagueID:         leagueID,
		Season:           lg.Season,
		Status:           lg.Status,
		PulledAt:         now.UTC(),
		PlayoffWeekStart: lg.Settings.PlayoffWeekStart,
		LastScoredWeek:   lg.Settings.LastScoredLeg,
	}
	for w := 1; w <= m.LastScoredWeek; w++ {
		m.Weeks = append(m.Weeks, w)
	}

	for file, path := range map[string]string{
		"users.json":           "/league/" + leagueID + "/users",
		"rosters.json":         "/league/" + leagueID + "/rosters",
		"winners_bracket.json": "/league/" + leagueID + "/winners_bracket",
		"losers_bracket.json":  "/league/" + leagueID + "/losers_bracket",
		"drafts.json":          "/league/" + leagueID + "/drafts",
	} {
		if err := fetch(file, path); err != nil {
			return "", Manifest{}, err
		}
	}
	for _, w := range m.Weeks {
		if err := fetch(weekFile("matchups", w), fmt.Sprintf("/league/%s/matchups/%d", leagueID, w)); err != nil {
			return "", Manifest{}, err
		}
		if err := fetch(weekFile("transactions", w), fmt.Sprintf("/league/%s/transactions/%d", leagueID, w)); err != nil {
			return "", Manifest{}, err
		}
	}

	var drafts []sleeper.Draft
	if err := json.Unmarshal(raw["drafts.json"], &drafts); err != nil {
		return "", Manifest{}, fmt.Errorf("season: parsing drafts: %w", err)
	}
	raw["draft_picks.json"] = []byte("[]")
	if len(drafts) > 0 {
		// Sleeper lists a league's drafts newest first; a season has one.
		m.DraftID = drafts[0].DraftID
		if err := fetch("draft_picks.json", "/draft/"+m.DraftID+"/picks"); err != nil {
			return "", Manifest{}, err
		}
	}

	players, err := playerSubset(c, raw)
	if err != nil {
		return "", Manifest{}, err
	}
	raw["players.json"] = players

	mb, err := json.Marshal(m)
	if err != nil {
		return "", Manifest{}, err
	}
	raw["manifest.json"] = mb

	dir := filepath.Join(root, m.Season)
	names := make([]string, 0, len(raw))
	for name := range raw {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := writeIndented(filepath.Join(dir, name), raw[name]); err != nil {
			return "", Manifest{}, err
		}
	}
	return dir, m, nil
}

// playerSubset cuts Sleeper's ~5 MB player dictionary down to the players
// the snapshot mentions: anyone rostered, drafted, or moved in a
// transaction. Position and name are what the reports need from it.
func playerSubset(c *sleeper.Client, raw map[string][]byte) ([]byte, error) {
	seen := map[string]bool{}
	for name, b := range raw {
		switch {
		case name == "rosters.json":
			var rs []sleeper.Roster
			if err := json.Unmarshal(b, &rs); err != nil {
				return nil, fmt.Errorf("season: parsing rosters: %w", err)
			}
			for _, r := range rs {
				for _, p := range r.Players {
					seen[p] = true
				}
			}
		case name == "draft_picks.json":
			var ps []sleeper.DraftPick
			if err := json.Unmarshal(b, &ps); err != nil {
				return nil, fmt.Errorf("season: parsing draft picks: %w", err)
			}
			for _, p := range ps {
				seen[p.PlayerID] = true
			}
		case filepath.Dir(name) == "matchups":
			var ms []sleeper.Matchup
			if err := json.Unmarshal(b, &ms); err != nil {
				return nil, fmt.Errorf("season: parsing %s: %w", name, err)
			}
			for _, m := range ms {
				for _, p := range m.Players {
					seen[p] = true
				}
			}
		case filepath.Dir(name) == "transactions":
			var ts []sleeper.Transaction
			if err := json.Unmarshal(b, &ts); err != nil {
				return nil, fmt.Errorf("season: parsing %s: %w", name, err)
			}
			for _, t := range ts {
				for p := range t.Adds {
					seen[p] = true
				}
				for p := range t.Drops {
					seen[p] = true
				}
			}
		}
	}

	// The dictionary is large; give it more time than the client's default.
	big := *c
	hc := *c.HTTPClient
	hc.Timeout = 2 * time.Minute
	big.HTTPClient = &hc
	b, err := big.Raw("/players/nfl")
	if err != nil {
		return nil, err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, fmt.Errorf("season: parsing player dictionary: %w", err)
	}
	subset := make(map[string]json.RawMessage, len(seen))
	for id := range seen {
		if p, ok := all[id]; ok {
			subset[id] = p
		}
	}
	return json.Marshal(subset)
}

func writeIndented(path string, b []byte) error {
	var buf bytes.Buffer
	if err := json.Indent(&buf, b, "", "  "); err != nil {
		return fmt.Errorf("season: %s is not JSON: %w", path, err)
	}
	buf.WriteByte('\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}
