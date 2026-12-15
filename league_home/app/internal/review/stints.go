package review

import (
	"sort"

	"leaguehome/internal/season"
)

// started indexes the regular season's lineups: the points each player
// scored in a starting slot, by roster and week. Bench points never count
// toward a team's score, so they never count toward a player's value to it.
type started map[int]map[string]map[int]float64 // roster -> player -> week -> points

func startedPoints(s *season.Season) started {
	out := started{}
	for _, w := range s.RegularSeasonWeeks() {
		for _, m := range s.Matchups[w] {
			for i, p := range m.Starters {
				if p == "" || p == "0" || i >= len(m.StartersPoints) {
					continue // empty slot
				}
				if out[m.RosterID] == nil {
					out[m.RosterID] = map[string]map[int]float64{}
				}
				if out[m.RosterID][p] == nil {
					out[m.RosterID][p] = map[int]float64{}
				}
				out[m.RosterID][p][w] = m.StartersPoints[i]
			}
		}
	}
	return out
}

// between sums a player's started points for a roster over weeks
// [from, to). to <= 0 means through the end of the regular season.
func (st started) between(roster int, player string, from, to int) float64 {
	var sum float64
	for w, pts := range st[roster][player] {
		if w >= from && (to <= 0 || w < to) {
			sum += pts
		}
	}
	return sum
}

// Stint is a player's time with one team: from the week it acquired him —
// by the draft or by an add — until the week he was next acquired by
// anyone. A drop without a pickup does not end it early, but a dropped
// player is no longer started, so he stops adding points regardless.
type Stint struct {
	PlayerID string
	RosterID int
	From     int // first week the player could count for the roster
	To       int // first week he no longer did; 0 = season's end
	// How he arrived: "draft", "keeper", "waiver", "free_agent", "trade",
	// or "commissioner".
	How string
	Bid int // winning FAAB bid, for waiver claims
}

type acquisition struct {
	Stint
	created int64
}

// stints builds every player's stints from the draft and the season's
// completed transactions, in the order they happened.
func stints(s *season.Season) []Stint {
	var acqs []acquisition
	for _, p := range s.Picks {
		how := "draft"
		if p.IsKeeper {
			how = "keeper"
		}
		acqs = append(acqs, acquisition{Stint: Stint{PlayerID: p.PlayerID, RosterID: p.RosterID, From: 1, How: how}})
	}
	for _, w := range s.Manifest.Weeks {
		for _, t := range s.Transactions[w] {
			if t.Status != "complete" {
				continue
			}
			for p, roster := range t.Adds {
				acqs = append(acqs, acquisition{
					Stint:   Stint{PlayerID: p, RosterID: roster, From: t.Leg, How: t.Type, Bid: t.Bid()},
					created: t.Created,
				})
			}
		}
	}
	sort.SliceStable(acqs, func(i, j int) bool {
		if acqs[i].From != acqs[j].From {
			return acqs[i].From < acqs[j].From
		}
		return acqs[i].created < acqs[j].created
	})
	next := map[string]int{} // player -> index of his next acquisition
	out := make([]Stint, len(acqs))
	for i := len(acqs) - 1; i >= 0; i-- {
		a := acqs[i].Stint
		if j, ok := next[a.PlayerID]; ok {
			a.To = acqs[j].From
		}
		next[a.PlayerID] = i
		out[i] = a
	}
	return out
}

// value is a stint's started points.
func (st started) value(x Stint) float64 { return st.between(x.RosterID, x.PlayerID, x.From, x.To) }
