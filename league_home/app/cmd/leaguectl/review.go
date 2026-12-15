package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"leaguehome/internal/core"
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
