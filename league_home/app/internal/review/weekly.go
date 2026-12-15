package review

import (
	"sort"

	"leaguehome/internal/season"
)

// GameLine is one head-to-head game, from the winner's side. For a tie,
// Winner and Loser are simply the two teams.
type GameLine struct {
	Week      int
	Winner    season.Team
	Loser     season.Team
	WinnerPts float64
	LoserPts  float64
	Margin    float64
	Combined  float64
}

// ScoreLine is one team's score in one week.
type ScoreLine struct {
	Team   season.Team
	Points float64
}

// WeekLine summarizes one regular season week.
type WeekLine struct {
	Week    int
	High    ScoreLine
	Low     ScoreLine
	Median  float64
	Closest GameLine
	Blowout GameLine
}

// WeeklyReport is the week by week section of the review.
type WeeklyReport struct {
	Weeks    []WeekLine
	Closest  []GameLine // the season's five narrowest games
	Blowouts []GameLine // the season's five widest
	// HighLoss is the highest score that lost; LowWin the lowest that won;
	// HighCombined the game with the most points between both teams.
	HighLoss     GameLine
	LowWin       GameLine
	HighCombined GameLine
	// WeeklyHighs counts how many weeks each team posted the top score,
	// most first; teams that never did are left out.
	WeeklyHighs []TeamCount
}

// TeamCount pairs a team with a count.
type TeamCount struct {
	Team  season.Team
	Count int
}

// Weekly summarizes every regular season week and the season's extremes.
func Weekly(s *season.Season, teams []season.Team) WeeklyReport {
	byRoster := map[int]season.Team{}
	for _, t := range teams {
		byRoster[t.RosterID] = t
	}
	var games []GameLine
	byWeek := map[int][]Game{}
	for _, g := range Games(s) {
		byWeek[g.Week] = append(byWeek[g.Week], g)
		// Each game appears once per side; keep the winner's side, or the
		// lower roster ID's side of a tie.
		if g.H2H == Win || (g.H2H == Tie && g.RosterID < g.Opponent) {
			games = append(games, GameLine{
				Week: g.Week, Winner: byRoster[g.RosterID], Loser: byRoster[g.Opponent],
				WinnerPts: round2(g.Points), LoserPts: round2(g.OppPoints),
				Margin: round2(g.Points - g.OppPoints), Combined: round2(g.Points + g.OppPoints),
			})
		}
	}

	var rep WeeklyReport
	highs := map[int]int{}
	for _, w := range s.RegularSeasonWeeks() {
		gs := byWeek[w]
		if len(gs) == 0 {
			continue
		}
		wl := WeekLine{Week: w, Median: round2(gs[0].Median)}
		for i, g := range gs {
			line := ScoreLine{Team: byRoster[g.RosterID], Points: round2(g.Points)}
			if i == 0 || g.Points > wl.High.Points {
				wl.High = line
			}
			if i == 0 || g.Points < wl.Low.Points {
				wl.Low = line
			}
		}
		highs[wl.High.Team.RosterID]++
		first := true
		for _, gl := range games {
			if gl.Week != w {
				continue
			}
			if first || gl.Margin < wl.Closest.Margin {
				wl.Closest = gl
			}
			if first || gl.Margin > wl.Blowout.Margin {
				wl.Blowout = gl
			}
			first = false
		}
		rep.Weeks = append(rep.Weeks, wl)
	}

	by := func(less func(a, b GameLine) bool) []GameLine {
		gs := append([]GameLine(nil), games...)
		sort.SliceStable(gs, func(i, j int) bool { return less(gs[i], gs[j]) })
		return gs
	}
	rep.Closest = head(by(func(a, b GameLine) bool { return a.Margin < b.Margin }), 5)
	rep.Blowouts = head(by(func(a, b GameLine) bool { return a.Margin > b.Margin }), 5)
	if len(games) > 0 {
		rep.HighLoss = by(func(a, b GameLine) bool { return a.LoserPts > b.LoserPts })[0]
		rep.LowWin = by(func(a, b GameLine) bool { return a.WinnerPts < b.WinnerPts })[0]
		rep.HighCombined = by(func(a, b GameLine) bool { return a.Combined > b.Combined })[0]
	}

	for id, n := range highs {
		rep.WeeklyHighs = append(rep.WeeklyHighs, TeamCount{Team: byRoster[id], Count: n})
	}
	sort.Slice(rep.WeeklyHighs, func(i, j int) bool {
		if rep.WeeklyHighs[i].Count != rep.WeeklyHighs[j].Count {
			return rep.WeeklyHighs[i].Count > rep.WeeklyHighs[j].Count
		}
		return rep.WeeklyHighs[i].Team.Owner() < rep.WeeklyHighs[j].Team.Owner()
	})
	return rep
}
