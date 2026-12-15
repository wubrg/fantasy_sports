package main

import (
	"bytes"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"leaguehome/internal/core"
	"leaguehome/internal/draft"
	"leaguehome/internal/league"
	"leaguehome/internal/review"
	"leaguehome/internal/season"
	"leaguehome/internal/sleeper"
)

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

// cmdPull archives a season's Sleeper data for the review commands.
func cmdPull(args []string) {
	fs := flag.NewFlagSet("pull", flag.ExitOnError)
	leagueID := fs.String("league", defaultLeagueID, "sleeper league id of the season to pull")
	rootFlag := fs.String("root", "", "directory holding season snapshots (default: "+season.DirFromRoot+" in the repo)")
	fs.Parse(args)

	root, err := season.Root(*rootFlag)
	if err != nil {
		fail("pull failed: %v", err)
	}
	dir, m, err := season.Pull(sleeper.New(), *leagueID, root, time.Now())
	if err != nil {
		fail("pull failed: %v", err)
	}
	fmt.Printf("pulled %s season (%s), weeks 1-%d, into %s\n", m.Season, m.Status, m.LastScoredWeek, dir)

	n, err := pullKeepers(*leagueID, m.Season, dir)
	if err != nil {
		fail("pull: pricing keepers: %v", err)
	}
	fmt.Printf("priced %d keepers under league rules into %s\n", n, season.KeepersFile)
	if m.PlayoffWeekStart > 0 && m.LastScoredWeek < m.PlayoffWeekStart-1 {
		fmt.Printf("note: the regular season runs through week %d; pull again once it is scored\n", m.PlayoffWeekStart-1)
	}
}

// loadSeason resolves -season/-root flags to a loaded snapshot and its teams.
func loadSeason(name string, args []string, extra func(*flag.FlagSet)) (*season.Season, []season.Team, *flag.FlagSet) {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	seasonFlag := fs.String("season", "", "season to review, e.g. 2026 (default: the latest pulled)")
	rootFlag := fs.String("root", "", "directory holding season snapshots (default: "+season.DirFromRoot+" in the repo)")
	if extra != nil {
		extra(fs)
	}
	fs.Parse(args)

	root, err := season.Root(*rootFlag)
	if err != nil {
		fail("%s failed: %v", name, err)
	}
	year := *seasonFlag
	if year == "" {
		if year, err = season.Latest(root); err != nil {
			fail("%s failed: %v", name, err)
		}
	}
	s, err := season.Load(filepath.Join(root, year))
	if err != nil {
		fail("%s failed: %v", name, err)
	}
	ms, err := league.Managers()
	if err != nil {
		fail("%s failed: %v", name, err)
	}
	teams := s.Teams(ms)
	for _, t := range teams {
		if !t.Known {
			fmt.Fprintf(os.Stderr, "warning: Sleeper user %s (%s) is not in internal/league/managers.json\n", t.Handle, t.OwnerID)
		}
	}
	if !s.RegularSeasonComplete() {
		fmt.Fprintf(os.Stderr, "note: snapshot scored through week %d of a regular season ending week %d\n",
			s.Manifest.LastScoredWeek, s.Manifest.PlayoffWeekStart-1)
	}
	for _, p := range review.Verify(s, review.Standings(s, teams)) {
		fmt.Fprintf(os.Stderr, "warning: %s\n", p)
	}
	return s, teams, fs
}

func cmdAwards(args []string) {
	s, teams, _ := loadSeason("awards", args, nil)
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "AWARD\tWINNER\tVALUE\tDETAIL\tRUNNER-UP\n")
	for _, a := range review.Awards(s, teams) {
		for i, w := range a.Winners {
			title := a.Title
			if i > 0 {
				title = "  (tied)"
			}
			ru := "-"
			if a.RunnerUp != nil && i == 0 {
				ru = fmt.Sprintf("%s %.2f%s", a.RunnerUp.Team.Owner(), a.RunnerUp.Value, gameDetail(*a.RunnerUp, " "))
			}
			fmt.Fprintf(tw, "%s\t%s\t%.2f\t%s\t%s\n", title, w.Team.Owner(), w.Value, gameDetail(w, ""), ru)
		}
	}
	tw.Flush()
}

func gameDetail(e review.Entry, lead string) string {
	if e.Opponent == nil {
		return ""
	}
	return fmt.Sprintf("%s(week %d vs %s)", lead, e.Week, e.Opponent.Owner())
}

func cmdLuck(args []string) {
	s, teams, _ := loadSeason("luck", args, nil)
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintf(tw, "OWNER\tH2H\tALL-PLAY\tEXP WINS\tLUCK\tLUCKY W\tUNLUCKY L\tOPP RANK\tPF\tPA\t\n")
	for _, r := range review.Luck(s, teams) {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%.1f\t%+.1f\t%d\t%d\t%.1f\t%.2f\t%.2f\t\n",
			r.Team.Owner(), r.H2H, r.AllPlay, r.Expected, r.Luck, r.LuckyWins, r.UnluckyLosses, r.AvgOppRank, r.PointsFor, r.PointsAgainst)
	}
	tw.Flush()
	fmt.Println("\nLUCK is head-to-head wins above what the team's scores earned against the whole league each week.")
	fmt.Println("LUCKY W: wins scored below the weekly median. UNLUCKY L: losses scored above it.")
	fmt.Println("OPP RANK: average weekly scoring rank of the opponents faced (1 = that week's top score).")
}

func cmdRecap(args []string) {
	var tmplFlag, outFlag *string
	s, teams, _ := loadSeason("recap", args, func(fs *flag.FlagSet) {
		tmplFlag = fs.String("template", "", "year in review template (default: "+review.TemplateFromRoot+" in the repo)")
		outFlag = fs.String("out", "", `where to write it (default: leagues/hit_or_miss/recaps/<season>/year-in-review.md; "-" for stdout)`)
	})

	r, err := review.Build(s, teams)
	if err != nil {
		fail("recap failed: %v", err)
	}
	tmplPath := *tmplFlag
	if tmplPath == "" {
		root, err := season.RepoRoot()
		if err != nil {
			fail("recap failed: %v; pass -template", err)
		}
		tmplPath = filepath.Join(root, review.TemplateFromRoot)
	}
	text, err := os.ReadFile(tmplPath)
	if err != nil {
		fail("recap failed: %v", err)
	}
	var buf bytes.Buffer
	if err := review.Render(&buf, string(text), r); err != nil {
		fail("recap failed: %v", err)
	}

	out := *outFlag
	if out == "-" {
		os.Stdout.Write(buf.Bytes())
		return
	}
	if out == "" {
		root, err := season.RepoRoot()
		if err != nil {
			fail("recap failed: %v; pass -out", err)
		}
		out = filepath.Join(root, "leagues/hit_or_miss/recaps", r.Season, "year-in-review.md")
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		fail("recap failed: %v", err)
	}
	if err := os.WriteFile(out, buf.Bytes(), 0o644); err != nil {
		fail("recap failed: %v", err)
	}
	fmt.Printf("wrote %s (%d lines)\n", out, strings.Count(buf.String(), "\n"))
}

// cmdDocs regenerates league_members.md's member and roles-history tables
// from managers.json and history.json. With -check it changes nothing and
// exits non-zero when the doc is out of date.
func cmdDocs(args []string) {
	fs := flag.NewFlagSet("docs", flag.ExitOnError)
	check := fs.Bool("check", false, "report whether the doc is current instead of rewriting it")
	fs.Parse(args)

	root, err := season.RepoRoot()
	if err != nil {
		fail("docs failed: %v", err)
	}
	path := filepath.Join(root, core.MembersDocPath)
	doc, err := os.ReadFile(path)
	if err != nil {
		fail("docs failed: %v", err)
	}
	svc := core.New(defaultLeagueID)
	ms, err := svc.Managers()
	if err != nil {
		fail("docs failed: %v", err)
	}
	h, err := svc.History()
	if err != nil {
		fail("docs failed: %v", err)
	}
	out, err := core.SyncMembersDoc(string(doc), core.MembersTables(ms, h))
	if err != nil {
		fail("docs failed: %v", err)
	}
	switch {
	case out == string(doc):
		fmt.Printf("%s is up to date\n", core.MembersDocPath)
	case *check:
		fail("%s is out of date: run `leaguectl docs`", core.MembersDocPath)
	default:
		if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
			fail("docs failed: %v", err)
		}
		fmt.Printf("updated %s\n", core.MembersDocPath)
	}
}

// pullKeepers prices the season's keepers with the draft room's keeper
// ledger — every prior season's draft and transactions plus the LM's
// rulings — and saves them into the snapshot. Sleeper's own keeper amounts
// do not follow the league's escalating ladder, so a review that used them
// would misstate what a keeper cost.
func pullKeepers(leagueID, year, dir string) (int, error) {
	c := sleeper.New()
	c.HTTPClient = &http.Client{Timeout: 120 * time.Second}
	rules := draft.DefaultRules()
	seasons, err := draft.LoadSeasons(c, leagueID, rules)
	if err != nil {
		return 0, err
	}
	cfg, err := draft.ResolveConfigDir("")
	if err != nil {
		return 0, err
	}
	overrides, err := draft.LoadOverrides(filepath.Join(cfg, "rulings.csv"))
	if err != nil {
		return 0, err
	}
	ledger, err := draft.BuildLedgerWithOverrides(seasons, rules, overrides)
	if err != nil {
		return 0, err
	}
	var ks []season.Keeper
	for _, e := range ledger.EntriesForSeason(year) {
		ks = append(ks, season.Keeper{
			PlayerID: e.PlayerID, OwnerID: e.OwnerID, Name: e.Name, Position: e.Position,
			KeepCount: e.KeepCount, LeaguePrice: e.LeaguePrice, SleeperAmount: e.SleeperAmount,
		})
	}
	return len(ks), season.WriteKeepers(dir, ks)
}

func cmdLineups(args []string) {
	s, teams, _ := loadSeason("lineups", args, nil)
	rep := review.Lineups(s, teams)
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintf(tw, "OWNER\tACTUAL\tOPTIMAL\tBENCH\tEFFICIENCY\tPERFECT WKS\tCOSTLY LOSSES\t\n")
	for _, r := range rep.Rows {
		fmt.Fprintf(tw, "%s\t%.2f\t%.2f\t%.2f\t%.1f%%\t%d\t%d\t\n", r.Team.Owner(), r.Actual, r.Optimal, r.Bench, 100*r.Efficiency, r.PerfectWeeks, r.CostlyLosses)
	}
	tw.Flush()
	fmt.Printf("\nLeague efficiency %.1f%%; %d head-to-head losses the best lineup would have won.\n", 100*rep.LeagueEfficiency, rep.CostlyLosses)
	fmt.Println("\nCostliest weeks:")
	for _, b := range rep.Costliest {
		flip := ""
		if b.FlippedResult {
			flip = " (would have won)"
		}
		fmt.Printf("  week %2d  %-18s %6.2f left on the bench: %s (%.2f) sat for %s (%.2f)%s\n",
			b.Week, b.Team.Owner(), b.Cost, b.Benched, b.BenchedPoints, b.Started, b.StartedPoints, flip)
	}
}

func cmdDraft(args []string) {
	s, teams, _ := loadSeason("draft", args, nil)
	rep := review.Draft(s, teams)
	if !rep.KeeperPricesFromLedger {
		fmt.Fprintln(os.Stderr, "warning: no keepers.json in the snapshot; keeper prices are Sleeper's recorded amounts (re-run pull)")
	}
	fmt.Printf("Auction line: %.1f points + %.2f per dollar (fit on %d auctioned players)\n\n", rep.Fit.Intercept, rep.Fit.PerDollar, len(rep.Picks)-len(rep.Keepers))
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintf(tw, "OWNER\tSPENT\tPICKS\tKEEPERS\tSTARTED PTS\tSHARE OF PF\tSURPLUS\t\n")
	for _, t := range rep.Teams {
		fmt.Fprintf(tw, "%s\t$%d\t%d\t%d\t%.2f\t%.0f%%\t%+.1f\t\n", t.Team.Owner(), t.Spent, t.Picks, t.Keepers, t.Points, 100*t.Share, t.Surplus)
	}
	tw.Flush()
	show := func(title string, ps []review.DraftPick) {
		fmt.Printf("\n%s:\n", title)
		for _, p := range ps {
			k := ""
			if p.Keeper {
				k = fmt.Sprintf(" keeper x%d", p.KeepCount)
			}
			fmt.Printf("  %-24s %-3s $%-3d %-18s %7.2f pts (expected %6.2f, %+7.2f)%s\n", p.Name, p.Position, p.Price, p.Team.Owner(), p.Points, p.Expected, p.Surplus, k)
		}
	}
	show("Bargains", rep.Bargains)
	show("Busts", rep.Busts)
	show("Keepers", rep.Keepers)
}

func cmdMoves(args []string) {
	s, teams, _ := loadSeason("moves", args, nil)
	rep := review.Moves(s, teams)
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintf(tw, "OWNER\tADDS\tFAAB SPENT\tPICKUP PTS\tTRADES\t\n")
	for _, t := range rep.Teams {
		fmt.Fprintf(tw, "%s\t%d\t$%d\t%.2f\t%d\t\n", t.Team.Owner(), t.Adds, t.FAABSpent, t.PickupPoints, t.Trades)
	}
	tw.Flush()
	show := func(title string, ps []review.Pickup) {
		fmt.Printf("\n%s:\n", title)
		for _, p := range ps {
			fmt.Printf("  %-24s week %2d  %-18s $%-3d %7.2f started pts\n", p.Player, p.Week, p.Team.Owner(), p.Bid, p.Points)
		}
	}
	show("Most productive pickups", rep.TopPickups)
	show("Best value per FAAB dollar", rep.BestValue)
	fmt.Println("\nTrades:")
	for _, t := range rep.Trades {
		fmt.Printf("  week %d\n", t.Week)
		for _, side := range t.Sides {
			mark := " "
			if side.Advanced {
				mark = "*"
			}
			var got []string
			for _, p := range side.Players {
				got = append(got, fmt.Sprintf("%s (%.2f)", p.Name, p.Points))
			}
			got = append(got, side.Picks...)
			if side.FAAB > 0 {
				got = append(got, fmt.Sprintf("$%d FAAB", side.FAAB))
			}
			fmt.Printf("   %s %-18s %7.2f  received %s\n", mark, side.Team.Owner(), side.Points, strings.Join(got, ", "))
		}
	}
}

func cmdWeekly(args []string) {
	s, teams, _ := loadSeason("weekly", args, nil)
	rep := review.Weekly(s, teams)
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "WEEK\tHIGH\tLOW\tMEDIAN\tCLOSEST\tBLOWOUT\n")
	for _, w := range rep.Weeks {
		fmt.Fprintf(tw, "%d\t%s %.2f\t%s %.2f\t%.2f\t%s over %s by %.2f\t%s over %s by %.2f\n", w.Week,
			w.High.Team.Owner(), w.High.Points, w.Low.Team.Owner(), w.Low.Points, w.Median,
			w.Closest.Winner.Owner(), w.Closest.Loser.Owner(), w.Closest.Margin,
			w.Blowout.Winner.Owner(), w.Blowout.Loser.Owner(), w.Blowout.Margin)
	}
	tw.Flush()
	line := func(g review.GameLine) string {
		return fmt.Sprintf("week %d, %s %.2f def. %s %.2f", g.Week, g.Winner.Owner(), g.WinnerPts, g.Loser.Owner(), g.LoserPts)
	}
	fmt.Println("\nClosest games:")
	for _, g := range rep.Closest {
		fmt.Printf("  %.2f  %s\n", g.Margin, line(g))
	}
	fmt.Println("Blowouts:")
	for _, g := range rep.Blowouts {
		fmt.Printf("  %.2f  %s\n", g.Margin, line(g))
	}
	fmt.Printf("Highest losing score: %s\nLowest winning score: %s\nMost combined points: %.2f, %s\n", line(rep.HighLoss), line(rep.LowWin), rep.HighCombined.Combined, line(rep.HighCombined))
	fmt.Print("Weekly high scores:")
	for _, c := range rep.WeeklyHighs {
		fmt.Printf(" %s %d,", c.Team.Owner(), c.Count)
	}
	fmt.Println()
}
