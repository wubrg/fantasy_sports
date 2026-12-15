package review

import (
	"fmt"
	"io"
	"strings"
	"text/template"
	"time"

	"leaguehome/internal/season"
)

// TemplateFromRoot is where the year in review template lives in a
// checkout. It is a plain file, not built into the binary, so the wording
// can be edited and re-rendered without a rebuild.
const TemplateFromRoot = "leagues/hit_or_miss/recaps/templates/year-in-review.md.tmpl"

// Recap is everything the year in review template can draw on: the
// output of every report, plus the season facts that frame them.
type Recap struct {
	LeagueName  string
	Season      string
	Weeks       int // regular season weeks covered
	Teams       int
	PlaysMedian bool
	// PlayoffTeams is how many teams the regular season sends to the
	// playoffs: Standings[:PlayoffTeams] qualified.
	PlayoffTeams int
	PulledAt     time.Time

	Standings []Standing
	Awards    []Award
	Luck      []LuckRow
}

// Award returns the award with the given key, for templates that place
// awards individually rather than ranging over them.
func (r Recap) Award(key string) (Award, error) {
	for _, a := range r.Awards {
		if a.Key == key {
			return a, nil
		}
	}
	return Award{}, fmt.Errorf("no award %q", key)
}

// Luckiest and Unluckiest are the two ends of the luck table.
func (r Recap) Luckiest() LuckRow   { return r.Luck[0] }
func (r Recap) Unluckiest() LuckRow { return r.Luck[len(r.Luck)-1] }

// Build runs every report for the season.
func Build(s *season.Season, teams []season.Team) (Recap, error) {
	if !s.RegularSeasonComplete() {
		return Recap{}, fmt.Errorf("review: the %s regular season is not finished in this snapshot (scored through week %d, playoffs start week %d); pull again once it is",
			s.Manifest.Season, s.Manifest.LastScoredWeek, s.Manifest.PlayoffWeekStart)
	}
	return Recap{
		LeagueName:   s.League.Name,
		Season:       s.Manifest.Season,
		Weeks:        len(s.RegularSeasonWeeks()),
		Teams:        len(teams),
		PlaysMedian:  playsMedian(s),
		PlayoffTeams: s.League.Settings.PlayoffTeams,
		PulledAt:     s.Manifest.PulledAt,
		Standings:    Standings(s, teams),
		Awards:       Awards(s, teams),
		Luck:         Luck(s, teams),
	}, nil
}

// Render executes the template text against the recap.
func Render(w io.Writer, text string, r Recap) error {
	t, err := template.New("year-in-review").Funcs(funcs).Option("missingkey=error").Parse(text)
	if err != nil {
		return fmt.Errorf("review: parsing template: %w", err)
	}
	if err := t.Execute(w, r); err != nil {
		return fmt.Errorf("review: rendering template: %w", err)
	}
	return nil
}

var funcs = template.FuncMap{
	// pts formats a score: 1518.28.
	"pts": func(x float64) string { return fmt.Sprintf("%.2f", x) },
	// signed formats a difference with its sign: +2.4, -1.0.
	"signed": func(x float64) string { return fmt.Sprintf("%+.1f", x) },
	// one formats to one decimal place.
	"one": func(x float64) string { return fmt.Sprintf("%.1f", x) },
	// pct formats a fraction as a winning percentage: .643.
	"pct": func(x float64) string { return strings.TrimPrefix(fmt.Sprintf("%.3f", x), "0") },
	// owners joins award winners' owners: "A" or "A and B".
	"owners": func(es []Entry) string {
		names := make([]string, len(es))
		for i, e := range es {
			names[i] = e.Team.Owner()
		}
		return strings.Join(names, " and ")
	},
	"add": func(a, b int) int { return a + b },
	"mul": func(a, b int) int { return a * b },
	// date formats a timestamp for a footer: December 15, 2026.
	"date": func(t time.Time) string { return t.Format("January 2, 2006") },
}
