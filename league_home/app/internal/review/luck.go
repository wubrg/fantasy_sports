package review

import (
	"sort"

	"leaguehome/internal/season"
)

// LuckRow sets a team's head-to-head record against the record its scores
// earned. The all-play record plays every team against every other team
// each week; a team's all-play winning percentage, applied to the games it
// actually played, is the number of head-to-head wins its scoring was
// worth. Whatever it won beyond that, it owes the schedule.
//
// The median game is left out of the luck measure because it has no
// opponent to be lucky about: it is already decided by scoring alone.
type LuckRow struct {
	Team     season.Team
	H2H      Record
	Median   Record
	AllPlay  Record
	Expected float64 // head-to-head wins the scoring was worth
	Luck     float64 // actual head-to-head wins minus Expected
	// LuckyWins are head-to-head wins scored below the week's median;
	// UnluckyLosses are head-to-head losses scored above it.
	LuckyWins     int
	UnluckyLosses int
	PointsFor     float64
	PointsAgainst float64
	// AvgOppRank is the average weekly scoring rank of the opponents
	// faced, 1 being the week's top score. Lower means a harder draw.
	AvgOppRank float64
}

// Luck computes every team's luck, luckiest first.
func Luck(s *season.Season, teams []season.Team) []LuckRow {
	rows := map[int]*LuckRow{}
	for _, t := range teams {
		rows[t.RosterID] = &LuckRow{Team: t}
	}
	games := Games(s)

	// Weekly scores, for all-play and opponent rank.
	type score struct {
		roster int
		pts    float64
	}
	weekly := map[int][]score{}
	for _, g := range games {
		weekly[g.Week] = append(weekly[g.Week], score{g.RosterID, g.Points})
	}
	rank := map[[2]int]int{} // (week, roster) -> rank, 1 = highest
	for w, ss := range weekly {
		for _, a := range ss {
			r := 1
			for _, b := range ss {
				if b.pts > a.pts {
					r++
				}
			}
			rank[[2]int{w, a.roster}] = r
		}
	}

	oppRankSum := map[int]int{}
	for _, g := range games {
		row, ok := rows[g.RosterID]
		if !ok {
			continue
		}
		row.H2H.add(g.H2H)
		row.Median.add(g.VsMedian)
		for _, other := range weekly[g.Week] {
			if other.roster != g.RosterID {
				row.AllPlay.add(compare(g.Points, other.pts))
			}
		}
		if g.H2H == Win && g.VsMedian == Loss {
			row.LuckyWins++
		}
		if g.H2H == Loss && g.VsMedian == Win {
			row.UnluckyLosses++
		}
		row.PointsFor += g.Points
		row.PointsAgainst += g.OppPoints
		oppRankSum[g.RosterID] += rank[[2]int{g.Week, g.Opponent}]
	}

	out := make([]LuckRow, 0, len(rows))
	for id, row := range rows {
		row.Expected = row.AllPlay.Pct() * float64(row.H2H.Games())
		row.Luck = row.H2H.WinValue() - row.Expected
		row.PointsFor = round2(row.PointsFor)
		row.PointsAgainst = round2(row.PointsAgainst)
		if n := row.H2H.Games(); n > 0 {
			row.AvgOppRank = float64(oppRankSum[id]) / float64(n)
		}
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Luck != out[j].Luck {
			return out[i].Luck > out[j].Luck
		}
		return out[i].Team.RosterID < out[j].Team.RosterID
	})
	return out
}
