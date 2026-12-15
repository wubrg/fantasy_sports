package review

import (
	"sort"

	"leaguehome/internal/season"
)

// DraftPick is one player seated by the auction, priced and judged by what
// he gave the team that bought him: his started points during his first
// stint there, before anyone else acquired him.
type DraftPick struct {
	Team     season.Team
	PlayerID string
	Name     string
	Position string
	Price    int
	Keeper   bool
	// KeepCount is how many seasons in a row the keeper has been kept,
	// this one included.
	KeepCount int
	Points    float64
	// Expected is the points the auction's own prices implied for a
	// player at this price (see DraftReport.Fit); Surplus is Points minus
	// Expected.
	Expected float64
	Surplus  float64
}

// DraftTeam totals a team's auction.
type DraftTeam struct {
	Team    season.Team
	Spent   int
	Picks   int
	Keepers int
	Points  float64 // started points from players the team drafted or kept
	// Share is Points as a fraction of all the team's points for.
	Share   float64
	Surplus float64
}

// Fit is the line through the auction's purchases relating price to
// points: Expected = Intercept + PerDollar * price.
type Fit struct{ Intercept, PerDollar float64 }

// DraftReport is the draft and keeper section of the review.
type DraftReport struct {
	Picks    []DraftPick
	Teams    []DraftTeam // greatest surplus first
	Bargains []DraftPick // the five largest surpluses
	Busts    []DraftPick // the five largest shortfalls
	Keepers  []DraftPick // greatest surplus first
	Fit      Fit
	// KeeperPricesFromLedger is false when the snapshot had no
	// keepers.json, so keeper prices are Sleeper's recorded amounts.
	KeeperPricesFromLedger bool
}

// Draft values the auction. The expected-points line is fit on auctioned
// players only — keeper prices are set by rule, not bid — and then applied
// to every pick, so a keeper's surplus says how his kept price compared to
// what the open market paid for the same production.
func Draft(s *season.Season, teams []season.Team) DraftReport {
	byRoster := map[int]season.Team{}
	for _, t := range teams {
		byRoster[t.RosterID] = t
	}
	st := startedPoints(s)
	firstStint := map[string]Stint{}
	for _, x := range stints(s) {
		if x.How == "draft" || x.How == "keeper" {
			if _, ok := firstStint[x.PlayerID]; !ok {
				firstStint[x.PlayerID] = x
			}
		}
	}

	rep := DraftReport{KeeperPricesFromLedger: s.Keepers != nil}
	for _, p := range s.Picks {
		dp := DraftPick{
			Team:     byRoster[p.RosterID],
			PlayerID: p.PlayerID,
			Name:     s.PlayerName(p.PlayerID),
			Position: p.Metadata.Position,
			Price:    p.Metadata.Dollars(),
			Keeper:   p.IsKeeper,
		}
		if dp.Position == "" {
			if ps := s.Positions(p.PlayerID); len(ps) > 0 {
				dp.Position = ps[0]
			}
		}
		if k, ok := s.Keepers[p.PlayerID]; ok && p.IsKeeper {
			dp.Price, dp.KeepCount = k.LeaguePrice, k.KeepCount
		}
		if x, ok := firstStint[p.PlayerID]; ok && x.RosterID == p.RosterID {
			dp.Points = round2(st.value(x))
		}
		rep.Picks = append(rep.Picks, dp)
	}

	var xs, ys []float64
	for _, p := range rep.Picks {
		if !p.Keeper {
			xs, ys = append(xs, float64(p.Price)), append(ys, p.Points)
		}
	}
	rep.Fit = fitLine(xs, ys)
	for i := range rep.Picks {
		p := &rep.Picks[i]
		p.Expected = round2(rep.Fit.Intercept + rep.Fit.PerDollar*float64(p.Price))
		p.Surplus = round2(p.Points - p.Expected)
	}

	pf := map[int]float64{}
	for _, g := range Games(s) {
		pf[g.RosterID] += g.Points
	}
	agg := map[int]*DraftTeam{}
	for _, t := range teams {
		agg[t.RosterID] = &DraftTeam{Team: t}
	}
	for _, p := range rep.Picks {
		dt, ok := agg[p.Team.RosterID]
		if !ok {
			continue
		}
		dt.Spent += p.Price
		dt.Picks++
		if p.Keeper {
			dt.Keepers++
		}
		dt.Points += p.Points
		dt.Surplus += p.Surplus
	}
	for id, dt := range agg {
		dt.Points, dt.Surplus = round2(dt.Points), round2(dt.Surplus)
		if pf[id] > 0 {
			dt.Share = dt.Points / pf[id]
		}
		rep.Teams = append(rep.Teams, *dt)
	}
	sort.Slice(rep.Teams, func(i, j int) bool {
		if rep.Teams[i].Surplus != rep.Teams[j].Surplus {
			return rep.Teams[i].Surplus > rep.Teams[j].Surplus
		}
		return rep.Teams[i].Team.RosterID < rep.Teams[j].Team.RosterID
	})

	bySurplus := append([]DraftPick(nil), rep.Picks...)
	sort.SliceStable(bySurplus, func(i, j int) bool { return bySurplus[i].Surplus > bySurplus[j].Surplus })
	rep.Bargains = head(bySurplus, 5)
	for i := len(bySurplus) - 1; i >= 0 && len(rep.Busts) < 5; i-- {
		rep.Busts = append(rep.Busts, bySurplus[i])
	}
	for _, p := range bySurplus {
		if p.Keeper {
			rep.Keepers = append(rep.Keepers, p)
		}
	}
	return rep
}

// fitLine is ordinary least squares of y on x.
func fitLine(xs, ys []float64) Fit {
	n := float64(len(xs))
	if n == 0 {
		return Fit{}
	}
	var sx, sy, sxx, sxy float64
	for i := range xs {
		sx += xs[i]
		sy += ys[i]
		sxx += xs[i] * xs[i]
		sxy += xs[i] * ys[i]
	}
	den := n*sxx - sx*sx
	if den == 0 {
		return Fit{Intercept: sy / n}
	}
	b := (n*sxy - sx*sy) / den
	return Fit{Intercept: (sy - b*sx) / n, PerDollar: b}
}

func head[T any](xs []T, n int) []T {
	if len(xs) > n {
		return xs[:n]
	}
	return xs
}
