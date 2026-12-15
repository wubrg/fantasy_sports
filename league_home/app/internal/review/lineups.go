package review

import (
	"sort"

	"leaguehome/internal/season"
	"leaguehome/internal/sleeper"
)

// slotEligible lists the positions each Sleeper lineup slot accepts.
// Slots not listed (BN, IR, taxi) are not starting slots.
var slotEligible = map[string][]string{
	"QB": {"QB"}, "RB": {"RB"}, "WR": {"WR"}, "TE": {"TE"}, "K": {"K"}, "DEF": {"DEF"},
	"FLEX":       {"RB", "WR", "TE"},
	"WRRB_FLEX":  {"RB", "WR"},
	"REC_FLEX":   {"WR", "TE"},
	"SUPER_FLEX": {"QB", "RB", "WR", "TE"},
}

// LineupRow is a team's lineup management over the regular season, judged
// against its best possible lineup each week: the highest score its
// roster could have produced in a legal lineup, knowing the results.
type LineupRow struct {
	Team       season.Team
	Actual     float64
	Optimal    float64
	Bench      float64 // Optimal - Actual: points left on the bench
	Efficiency float64 // Actual / Optimal
	// PerfectWeeks are weeks the team started its best possible lineup.
	PerfectWeeks int
	// CostlyLosses are head-to-head losses the best lineup would have won.
	CostlyLosses int
}

// Benching is one costly lineup decision: the week a team left the most
// on its bench, with the benched player who would have helped most and the
// starter he would have replaced.
type Benching struct {
	Team          season.Team
	Week          int
	Cost          float64 // points the best lineup would have added
	Benched       string
	BenchedPoints float64
	Started       string
	StartedPoints float64
	// FlippedResult is true when the best lineup would have won a game
	// the team lost.
	FlippedResult bool

	benchedID string
}

// shareSlot reports whether two players could fill the same starting slot.
func shareSlot(s *season.Season, a, b string) bool {
	for _, pos := range s.League.RosterPositions {
		if el, ok := slotEligible[pos]; ok && eligible(s.Positions(a), el) && eligible(s.Positions(b), el) {
			return true
		}
	}
	return false
}

// LineupReport is the lineup section of the review.
type LineupReport struct {
	Rows      []LineupRow // most efficient first
	Costliest []Benching  // the season's five most expensive weeks
	// LeagueEfficiency is the whole league's actual points over its
	// optimal points.
	LeagueEfficiency float64
	CostlyLosses     int
}

// optimalLineup picks the best legal lineup from a week's roster and
// returns its score and the players in it. Slots are filled from the most
// restrictive to the most permissive, each with the best remaining
// eligible player; with nested eligibility (a flex accepts everything a
// position slot does), that is optimal.
func optimalLineup(s *season.Season, m sleeper.Matchup) (float64, map[string]bool) {
	var slots [][]string
	for _, pos := range s.League.RosterPositions {
		if el, ok := slotEligible[pos]; ok {
			slots = append(slots, el)
		}
	}
	sort.SliceStable(slots, func(i, j int) bool { return len(slots[i]) < len(slots[j]) })

	used := map[string]bool{}
	var total float64
	for _, el := range slots {
		best, bestPts := "", -1e9
		for _, p := range m.Players {
			if used[p] || !eligible(s.Positions(p), el) {
				continue
			}
			if pts := m.PlayersPoints[p]; pts > bestPts || (pts == bestPts && p < best) {
				best, bestPts = p, pts
			}
		}
		if best != "" {
			used[best] = true
			total += bestPts
		}
	}
	return total, used
}

func eligible(positions, slot []string) bool {
	for _, p := range positions {
		for _, e := range slot {
			if p == e {
				return true
			}
		}
	}
	return false
}

// Lineups judges every team's lineups against its best possible ones.
func Lineups(s *season.Season, teams []season.Team) LineupReport {
	rows := map[int]*LineupRow{}
	for _, t := range teams {
		rows[t.RosterID] = &LineupRow{Team: t}
	}
	byRoster := map[int]season.Team{}
	for _, t := range teams {
		byRoster[t.RosterID] = t
	}
	results := map[[2]int]Game{}
	for _, g := range Games(s) {
		results[[2]int{g.Week, g.RosterID}] = g
	}

	var rep LineupReport
	var benchings []Benching
	var actualAll, optimalAll float64
	for _, w := range s.RegularSeasonWeeks() {
		for _, m := range s.Matchups[w] {
			row, ok := rows[m.RosterID]
			if !ok {
				continue
			}
			opt, inBest := optimalLineup(s, m)
			if opt < m.Points {
				opt = m.Points // a lineup Sleeper scored is legal by definition
			}
			row.Actual += m.Points
			row.Optimal += opt
			actualAll += m.Points
			optimalAll += opt
			cost := round2(opt - m.Points)
			if cost <= 0 {
				row.PerfectWeeks++
				continue
			}
			g, played := results[[2]int{w, m.RosterID}]
			flipped := played && g.H2H != Win && opt > g.OppPoints
			if flipped {
				row.CostlyLosses++
				rep.CostlyLosses++
			}

			b := Benching{Team: byRoster[m.RosterID], Week: w, Cost: cost, FlippedResult: flipped}
			starters := map[string]bool{}
			for _, p := range m.Starters {
				starters[p] = true
			}
			for _, p := range m.Players {
				if inBest[p] && !starters[p] && (b.Benched == "" || m.PlayersPoints[p] > b.BenchedPoints) {
					b.Benched, b.BenchedPoints, b.benchedID = s.PlayerName(p), m.PlayersPoints[p], p
				}
			}
			// Pair him with the weakest starter the best lineup dropped who
			// could have filled the same slot, so the swap is a real one.
			first := true
			for _, p := range m.Starters {
				if p == "" || p == "0" || inBest[p] || !shareSlot(s, b.benchedID, p) {
					continue
				}
				if first || m.PlayersPoints[p] < b.StartedPoints {
					b.Started, b.StartedPoints, first = s.PlayerName(p), m.PlayersPoints[p], false
				}
			}
			benchings = append(benchings, b)
		}
	}

	for _, row := range rows {
		row.Actual, row.Optimal = round2(row.Actual), round2(row.Optimal)
		row.Bench = round2(row.Optimal - row.Actual)
		if row.Optimal > 0 {
			row.Efficiency = row.Actual / row.Optimal
		}
		rep.Rows = append(rep.Rows, *row)
	}
	sort.Slice(rep.Rows, func(i, j int) bool {
		if rep.Rows[i].Efficiency != rep.Rows[j].Efficiency {
			return rep.Rows[i].Efficiency > rep.Rows[j].Efficiency
		}
		return rep.Rows[i].Team.RosterID < rep.Rows[j].Team.RosterID
	})
	sort.SliceStable(benchings, func(i, j int) bool { return benchings[i].Cost > benchings[j].Cost })
	if len(benchings) > 5 {
		benchings = benchings[:5]
	}
	rep.Costliest = benchings
	if optimalAll > 0 {
		rep.LeagueEfficiency = actualAll / optimalAll
	}
	return rep
}
