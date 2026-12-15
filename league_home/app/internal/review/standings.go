package review

import (
	"fmt"
	"math"
	"sort"

	"leaguehome/internal/season"
)

// Standing is one team's regular season line.
type Standing struct {
	Rank int
	Team season.Team
	// Record is the record the league ranks by: head-to-head plus, when the
	// league plays it, the game against the median.
	Record        Record
	H2H           Record
	Median        Record
	PointsFor     float64
	PointsAgainst float64
}

// Standings ranks every team by wins, then points for — Sleeper's own
// order for the regular season table.
func Standings(s *season.Season, teams []season.Team) []Standing {
	byRoster := map[int]*Standing{}
	for _, t := range teams {
		byRoster[t.RosterID] = &Standing{Team: t}
	}
	median := playsMedian(s)
	for _, g := range Games(s) {
		st, ok := byRoster[g.RosterID]
		if !ok {
			continue
		}
		st.H2H.add(g.H2H)
		st.Record.add(g.H2H)
		if median {
			st.Median.add(g.VsMedian)
			st.Record.add(g.VsMedian)
		}
		st.PointsFor += g.Points
		st.PointsAgainst += g.OppPoints
	}

	out := make([]Standing, 0, len(byRoster))
	for _, st := range byRoster {
		st.PointsFor = round2(st.PointsFor)
		st.PointsAgainst = round2(st.PointsAgainst)
		out = append(out, *st)
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := out[i].Record.WinValue(), out[j].Record.WinValue(); a != b {
			return a > b
		}
		if out[i].PointsFor != out[j].PointsFor {
			return out[i].PointsFor > out[j].PointsFor
		}
		return out[i].Team.RosterID < out[j].Team.RosterID
	})
	for i := range out {
		out[i].Rank = i + 1
	}
	return out
}

// Verify checks the computed standings against the records and points
// Sleeper stores on each roster, which cover the regular season only. A
// mismatch means the review would misstate somebody's season — a scoring
// correction pulled into one file but not the other, or a misread of how
// the league scores the median game — so it is surfaced, not ignored.
func Verify(s *season.Season, standings []Standing) []string {
	if !s.RegularSeasonComplete() {
		return nil // Sleeper's rosters run ahead of a partial snapshot.
	}
	var problems []string
	byRoster := map[int]Standing{}
	for _, st := range standings {
		byRoster[st.Team.RosterID] = st
	}
	for _, r := range s.Rosters {
		st := byRoster[r.RosterID]
		got := st.Record
		want := Record{r.Settings.Wins, r.Settings.Losses, r.Settings.Ties}
		if got != want {
			problems = append(problems, fmt.Sprintf("%s: computed record %s, Sleeper has %s", st.Team.Owner(), got, want))
		}
		if math.Abs(st.PointsFor-r.PointsFor()) > 0.011 {
			problems = append(problems, fmt.Sprintf("%s: computed points for %.2f, Sleeper has %.2f", st.Team.Owner(), st.PointsFor, r.PointsFor()))
		}
		if math.Abs(st.PointsAgainst-r.PointsAgainst()) > 0.011 {
			problems = append(problems, fmt.Sprintf("%s: computed points against %.2f, Sleeper has %.2f", st.Team.Owner(), st.PointsAgainst, r.PointsAgainst()))
		}
	}
	return problems
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }
