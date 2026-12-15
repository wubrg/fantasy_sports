// Package review computes the reports a season review is built from —
// standings, awards, luck — out of a season snapshot, and renders them
// through a template into the year in review. Every report is a pure
// function of the snapshot, so it can be checked on its own (leaguectl
// awards, leaguectl luck) before the recap aggregates it.
//
// The year in review covers the regular season only. The playoffs are
// reviewed separately.
package review

import (
	"fmt"
	"sort"

	"leaguehome/internal/season"
)

// Result is the outcome of one game for one team.
type Result int

const (
	Loss Result = iota
	Tie
	Win
)

// Record is a win-loss-tie tally.
type Record struct{ Wins, Losses, Ties int }

func (r *Record) add(res Result) {
	switch res {
	case Win:
		r.Wins++
	case Loss:
		r.Losses++
	default:
		r.Ties++
	}
}

// Games is the number of games in the record.
func (r Record) Games() int { return r.Wins + r.Losses + r.Ties }

// WinValue counts a tie as half a win.
func (r Record) WinValue() float64 { return float64(r.Wins) + float64(r.Ties)/2 }

// Pct is the winning percentage, ties counting half.
func (r Record) Pct() float64 {
	if r.Games() == 0 {
		return 0
	}
	return r.WinValue() / float64(r.Games())
}

func (r Record) String() string {
	if r.Ties > 0 {
		return fmt.Sprintf("%d-%d-%d", r.Wins, r.Losses, r.Ties)
	}
	return fmt.Sprintf("%d-%d", r.Wins, r.Losses)
}

// Game is one team's result in one regular season week: the head-to-head
// game against its opponent and, in a league that plays it, the game
// against the league median.
type Game struct {
	Week      int
	RosterID  int
	Points    float64
	Opponent  int
	OppPoints float64
	// Median is the week's median score across every team. A team beats
	// the median by scoring above it, which with twelve teams is the same
	// as finishing in the week's top six.
	Median   float64
	H2H      Result
	VsMedian Result
}

func compare(a, b float64) Result {
	switch {
	case a > b:
		return Win
	case a < b:
		return Loss
	}
	return Tie
}

// Games lists every team's regular season games, ordered by week and then
// roster. A roster without an opponent that week (a bye) is skipped.
func Games(s *season.Season) []Game {
	var out []Game
	for _, w := range s.RegularSeasonWeeks() {
		ms := s.Matchups[w]
		pts := make([]float64, 0, len(ms))
		byMatch := map[int][]int{}
		for i, m := range ms {
			pts = append(pts, m.Points)
			if m.MatchupID != 0 {
				byMatch[m.MatchupID] = append(byMatch[m.MatchupID], i)
			}
		}
		median := medianOf(pts)
		for _, idx := range byMatch {
			if len(idx) != 2 {
				continue
			}
			for k, i := range idx {
				me, opp := ms[i], ms[idx[1-k]]
				out = append(out, Game{
					Week:      w,
					RosterID:  me.RosterID,
					Points:    me.Points,
					Opponent:  opp.RosterID,
					OppPoints: opp.Points,
					Median:    median,
					H2H:       compare(me.Points, opp.Points),
					VsMedian:  compare(me.Points, median),
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Week != out[j].Week {
			return out[i].Week < out[j].Week
		}
		return out[i].RosterID < out[j].RosterID
	})
	return out
}

func medianOf(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// playsMedian reports whether the league counts a game against the median.
func playsMedian(s *season.Season) bool {
	return s.League.Settings.LeagueAverageMatch == 1
}
