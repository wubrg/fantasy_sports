// Package sleeper is a minimal client for the subset of Sleeper's public,
// keyless REST API (https://docs.sleeper.com) the league home tool needs:
// league settings, rosters, users, matchups, and the current NFL state,
// plus the drafts, transactions, season stats, and player dictionary the
// draft room builds on (see draft.go).
package sleeper

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.sleeper.app/v1"

// Client talks to the Sleeper API. BaseURL is overridable so tests can point
// it at an httptest server instead of the real API.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
}

// New returns a Client configured for the real Sleeper API.
func New() *Client {
	return &Client{
		BaseURL:    defaultBaseURL,
		HTTPClient: &http.Client{Timeout: 10 * time.Second},
	}
}

// League describes the subset of league settings this tool needs.
type League struct {
	LeagueID         string             `json:"league_id"`
	Name             string             `json:"name"`
	Season           string             `json:"season"`
	Status           string             `json:"status"`
	PreviousLeagueID string             `json:"previous_league_id"`
	ScoringSettings  map[string]float64 `json:"scoring_settings"`
	// RosterPositions lists every roster slot in lineup order, with bench
	// slots as "BN" (e.g. QB, RB, RB, WR, WR, WR, TE, FLEX, DEF, BN...).
	// Counting it is how the draft room derives starter requirements and
	// total roster size.
	RosterPositions []string `json:"roster_positions"`
	Settings        struct {
		WaiverBudget     int `json:"waiver_budget"`
		PlayoffWeekStart int `json:"playoff_week_start"`
		NumTeams         int `json:"num_teams"`
		PlayoffTeams     int `json:"playoff_teams"`
		// LastScoredLeg is the last week Sleeper has finalized scores for.
		LastScoredLeg int `json:"last_scored_leg"`
		// LeagueAverageMatch is 1 when each team also plays the league
		// median every week, which doubles the games in every record.
		LeagueAverageMatch int `json:"league_average_match"`
	} `json:"settings"`
}

// Roster is one team's roster, record, and waiver budget usage.
type Roster struct {
	RosterID int    `json:"roster_id"`
	OwnerID  string `json:"owner_id"`
	// Players lists every player ID on the roster. Rosters carry forward
	// between seasons, so before a draft this still holds last season's
	// squad — which is the pool of keeper candidates.
	Players  []string `json:"players"`
	Settings struct {
		Wins             int `json:"wins"`
		Losses           int `json:"losses"`
		Ties             int `json:"ties"`
		FPts             int `json:"fpts"`
		FPtsDecimal      int `json:"fpts_decimal"`
		FPtsAgainst      int `json:"fpts_against"`
		FPtsAgainstDec   int `json:"fpts_against_decimal"`
		WaiverBudgetUsed int `json:"waiver_budget_used"`
	} `json:"settings"`
}

// PointsFor returns the roster's total points for as a float (fpts.fpts_decimal).
func (r Roster) PointsFor() float64 {
	return float64(r.Settings.FPts) + float64(r.Settings.FPtsDecimal)/100
}

// PointsAgainst returns the roster's total points against as a float.
func (r Roster) PointsAgainst() float64 {
	return float64(r.Settings.FPtsAgainst) + float64(r.Settings.FPtsAgainstDec)/100
}

// User is a league member account.
type User struct {
	UserID      string `json:"user_id"`
	DisplayName string `json:"display_name"`
	Metadata    struct {
		TeamName string `json:"team_name"`
	} `json:"metadata"`
}

// TeamName returns the user's custom team name, falling back to their
// display name if they haven't set one.
func (u User) TeamName() string {
	if u.Metadata.TeamName != "" {
		return u.Metadata.TeamName
	}
	return u.DisplayName
}

// Matchup is one roster's side of a head-to-head matchup in a given week.
// Two entries share the same MatchupID.
type Matchup struct {
	RosterID  int     `json:"roster_id"`
	MatchupID int     `json:"matchup_id"`
	Points    float64 `json:"points"`
	// Starters lists the player IDs in the starting lineup, in slot order
	// (see League.RosterPositions); StartersPoints is aligned with it.
	// Players is every player on the roster that week, starters and bench,
	// and PlayersPoints scores each of them under the league's settings.
	Starters       []string           `json:"starters"`
	StartersPoints []float64          `json:"starters_points"`
	Players        []string           `json:"players"`
	PlayersPoints  map[string]float64 `json:"players_points"`
}

// NFLState describes the current NFL season/week, used to default
// "what week is it" without the caller having to pass one in.
type NFLState struct {
	Season      string `json:"season"`
	SeasonType  string `json:"season_type"`
	Week        int    `json:"week"`
	DisplayWeek int    `json:"display_week"`
}

// getFresh is get, for the two endpoints whose whole value is being current.
//
// Sleeper serves the draft object and its picks through Cloudflare with
// `cache-control: public, s-maxage=30, stale-while-revalidate=300`, so a plain
// request can hand back a response half a minute old — measured on a live
// draft, `cf-cache-status: HIT` with the `age` header climbing toward thirty.
// Polling such an endpoint every second re-reads identical bytes thirty times
// and learns nothing; the board sat up to half a minute behind the room while
// spending its whole call budget to do it.
//
// The unique parameter makes each request its own cache key, so it reaches
// origin. Used deliberately and only here: everything else this client fetches
// — the player dictionary, rosters, season stats — is either immutable or
// changes on the scale of days, and is far better served from the edge.
//
// The cost is that these two now miss the cache every time, so the poll
// interval is what keeps the volume reasonable. See defaultPollInterval.
func (c *Client) getFresh(path string, out interface{}) error {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return c.get(fmt.Sprintf("%s%s_=%d", path, sep, time.Now().UnixNano()), out)
}

func (c *Client) get(path string, out interface{}) error {
	resp, err := c.HTTPClient.Get(c.BaseURL + path)
	if err != nil {
		return fmt.Errorf("sleeper: GET %s: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("sleeper: GET %s: unexpected status %d", path, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("sleeper: GET %s: decoding response: %w", path, err)
	}
	return nil
}

// Raw fetches path and returns the response body as-is, for callers that
// archive Sleeper's own JSON rather than the subset this client decodes.
func (c *Client) Raw(path string) ([]byte, error) {
	resp, err := c.HTTPClient.Get(c.BaseURL + path)
	if err != nil {
		return nil, fmt.Errorf("sleeper: GET %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sleeper: GET %s: unexpected status %d", path, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("sleeper: GET %s: reading response: %w", path, err)
	}
	return body, nil
}

// League fetches league settings for leagueID.
func (c *Client) League(leagueID string) (League, error) {
	var l League
	err := c.get("/league/"+leagueID, &l)
	return l, err
}

// Rosters fetches every roster in leagueID.
func (c *Client) Rosters(leagueID string) ([]Roster, error) {
	var rosters []Roster
	err := c.get("/league/"+leagueID+"/rosters", &rosters)
	return rosters, err
}

// Users fetches every user (league member) in leagueID.
func (c *Client) Users(leagueID string) ([]User, error) {
	var users []User
	err := c.get("/league/"+leagueID+"/users", &users)
	return users, err
}

// Matchups fetches every roster's matchup entry for the given week.
func (c *Client) Matchups(leagueID string, week int) ([]Matchup, error) {
	var matchups []Matchup
	err := c.get(fmt.Sprintf("/league/%s/matchups/%d", leagueID, week), &matchups)
	return matchups, err
}

// State fetches the current NFL season/week.
func (c *Client) State() (NFLState, error) {
	var s NFLState
	err := c.get("/state/nfl", &s)
	return s, err
}
