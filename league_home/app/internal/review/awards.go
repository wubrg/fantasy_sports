package review

import (
	"sort"

	"leaguehome/internal/season"
)

// Entry is one team's claim on an award: a season total, or a single
// game's score with the week and opponent it came against.
type Entry struct {
	Team  season.Team
	Value float64
	// Week and Opponent are set for single-game awards only.
	Week     int
	Opponent *season.Team
}

// Award is one of the league's season trophies, decided on the regular
// season. Winners holds more than one entry only on an exact tie.
type Award struct {
	Key       string
	Title     string
	Criterion string
	Winners   []Entry
	// RunnerUp is the best entry from a team that did not win, or nil.
	RunnerUp *Entry
}

// Awards decides the regular season awards from league_fees_and_dues.md.
// Those that turn on the playoffs — the champion, The Scrub Life, the
// toilet bowl and the Sack-O — belong to the playoff review.
//
// The single-game awards count regular season games only. Points against
// is head-to-head: the median game has no opponent.
func Awards(s *season.Season, teams []season.Team) []Award {
	standings := Standings(s, teams)
	byRoster := map[int]season.Team{}
	for _, t := range teams {
		byRoster[t.RosterID] = t
	}

	var pf, pa []Entry
	for _, st := range standings {
		pf = append(pf, Entry{Team: st.Team, Value: st.PointsFor})
		pa = append(pa, Entry{Team: st.Team, Value: st.PointsAgainst})
	}
	var games []Entry
	for _, g := range Games(s) {
		opp := byRoster[g.Opponent]
		games = append(games, Entry{Team: byRoster[g.RosterID], Value: round2(g.Points), Week: g.Week, Opponent: &opp})
	}

	return []Award{
		decide("points-farmer", "Points Farmer", "Most points for", pf, true),
		decide("taco", "The Taco", "Fewest points for", pf, false),
		decide("lady-luck", "Lady Luck", "Most points against", pa, true),
		decide("strong-man", "The Strong Man", "Most points in a single game", games, true),
		decide("eli", "The Eli", "Fewest points in a single game", games, false),
	}
}

// decide ranks entries, highest first when most is true, and takes every
// entry tied for first as a winner.
func decide(key, title, criterion string, entries []Entry, most bool) Award {
	a := Award{Key: key, Title: title, Criterion: criterion}
	if len(entries) == 0 {
		return a
	}
	es := append([]Entry(nil), entries...)
	sort.SliceStable(es, func(i, j int) bool {
		if most {
			return es[i].Value > es[j].Value
		}
		return es[i].Value < es[j].Value
	})
	won := map[int]bool{}
	for _, e := range es {
		if e.Value != es[0].Value {
			break
		}
		a.Winners = append(a.Winners, e)
		won[e.Team.RosterID] = true
	}
	for _, e := range es {
		if !won[e.Team.RosterID] {
			e := e
			a.RunnerUp = &e
			break
		}
	}
	return a
}
