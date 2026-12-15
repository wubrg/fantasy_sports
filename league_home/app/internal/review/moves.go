package review

import (
	"fmt"
	"sort"

	"leaguehome/internal/season"
	"leaguehome/internal/sleeper"
)

// Pickup is a waiver claim or free agent add, valued by the started points
// the player gave the team before anyone else acquired him.
type Pickup struct {
	Team   season.Team
	Player string
	Week   int
	How    string // "waiver" or "free_agent"
	Bid    int
	Points float64
}

// MovesTeam totals a team's activity on the wire.
type MovesTeam struct {
	Team         season.Team
	FAABSpent    int
	Adds         int
	Trades       int
	PickupPoints float64 // started points from waiver and free agent adds
}

// TradeSide is what one team received in a trade, valued by the started
// points each player gave it before anyone else acquired him. Draft picks
// and FAAB are listed but not valued.
type TradeSide struct {
	Team     season.Team
	Players  []TradedPlayer
	Picks    []string
	FAAB     int
	Points   float64
	Advanced bool // true for the side whose players scored more
}

// TradedPlayer is one player received in a trade.
type TradedPlayer struct {
	Name   string
	Points float64
}

// Trade is a completed trade.
type Trade struct {
	Week  int
	Sides []TradeSide
}

// MovesReport is the waivers and trades section of the review.
type MovesReport struct {
	Teams      []MovesTeam // most pickup points first
	TopPickups []Pickup    // the five most productive adds
	// BestValue are the five most productive adds per FAAB dollar, among
	// claims that cost something.
	BestValue  []Pickup
	FreeAgents int // adds that cost nothing
	Trades     []Trade
	FAABBudget int
}

// Moves values the season's transactions through the regular season.
func Moves(s *season.Season, teams []season.Team) MovesReport {
	byRoster := map[int]season.Team{}
	agg := map[int]*MovesTeam{}
	for _, t := range teams {
		byRoster[t.RosterID] = t
		agg[t.RosterID] = &MovesTeam{Team: t}
	}
	st := startedPoints(s)
	stintOf := map[[3]any]Stint{} // (player, roster, week) -> stint begun by that acquisition
	for _, x := range stints(s) {
		stintOf[[3]any{x.PlayerID, x.RosterID, x.From}] = x
	}
	regular := map[int]bool{}
	for _, w := range s.RegularSeasonWeeks() {
		regular[w] = true
	}

	rep := MovesReport{FAABBudget: s.League.Settings.WaiverBudget}
	var pickups []Pickup
	for _, w := range s.Manifest.Weeks {
		if !regular[w] {
			continue
		}
		for _, t := range s.Transactions[w] {
			if t.Status != "complete" {
				continue
			}
			switch t.Type {
			case "waiver", "free_agent":
				for p, roster := range t.Adds {
					pk := Pickup{Team: byRoster[roster], Player: s.PlayerName(p), Week: t.Leg, How: t.Type, Bid: t.Bid(),
						Points: round2(st.value(stintOf[[3]any{p, roster, t.Leg}]))}
					pickups = append(pickups, pk)
					if a, ok := agg[roster]; ok {
						a.Adds++
						a.FAABSpent += pk.Bid
						a.PickupPoints += pk.Points
					}
					if pk.Bid == 0 {
						rep.FreeAgents++
					}
				}
			case "trade":
				rep.Trades = append(rep.Trades, trade(s, t, st, stintOf, byRoster))
				for _, r := range t.RosterIDs {
					if a, ok := agg[r]; ok {
						a.Trades++
					}
				}
			}
		}
	}

	for _, a := range agg {
		a.PickupPoints = round2(a.PickupPoints)
		rep.Teams = append(rep.Teams, *a)
	}
	sort.Slice(rep.Teams, func(i, j int) bool {
		if rep.Teams[i].PickupPoints != rep.Teams[j].PickupPoints {
			return rep.Teams[i].PickupPoints > rep.Teams[j].PickupPoints
		}
		return rep.Teams[i].Team.RosterID < rep.Teams[j].Team.RosterID
	})

	sort.SliceStable(pickups, func(i, j int) bool { return pickups[i].Points > pickups[j].Points })
	rep.TopPickups = head(pickups, 5)
	var paid []Pickup
	for _, p := range pickups {
		if p.Bid > 0 {
			paid = append(paid, p)
		}
	}
	sort.SliceStable(paid, func(i, j int) bool {
		return paid[i].Points/float64(paid[i].Bid) > paid[j].Points/float64(paid[j].Bid)
	})
	rep.BestValue = head(paid, 5)
	return rep
}

func trade(s *season.Season, tx sleeper.Transaction, st started, stintOf map[[3]any]Stint, byRoster map[int]season.Team) Trade {
	rosters := tx.RosterIDs
	sides := map[int]*TradeSide{}
	for _, r := range rosters {
		sides[r] = &TradeSide{Team: byRoster[r]}
	}
	for p, roster := range tx.Adds {
		side, ok := sides[roster]
		if !ok {
			continue
		}
		pts := round2(st.value(stintOf[[3]any{p, roster, tx.Leg}]))
		side.Players = append(side.Players, TradedPlayer{Name: s.PlayerName(p), Points: pts})
		side.Points += pts
	}
	for _, dp := range tx.DraftPicks {
		if side, ok := sides[dp.OwnerID]; ok {
			side.Picks = append(side.Picks, fmt.Sprintf("%s round %d pick (originally %s)", dp.Season, dp.Round, byRoster[dp.RosterID].Owner()))
		}
	}
	for _, b := range tx.WaiverBudget {
		if side, ok := sides[b.Receiver]; ok {
			side.FAAB += b.Amount
		}
	}

	out := Trade{Week: tx.Leg}
	best := -1.0
	for _, r := range rosters {
		side := sides[r]
		side.Points = round2(side.Points)
		sort.Slice(side.Players, func(i, j int) bool { return side.Players[i].Points > side.Players[j].Points })
		out.Sides = append(out.Sides, *side)
		if side.Points > best {
			best = side.Points
		}
	}
	winners := 0
	for _, side := range out.Sides {
		if side.Points == best {
			winners++
		}
	}
	if winners == 1 {
		for i := range out.Sides {
			out.Sides[i].Advanced = out.Sides[i].Points == best
		}
	}
	return out
}
