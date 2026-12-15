package draft

import (
	"fmt"
	"strings"

	"leaguehome/internal/league"
)

// Owners maps a Sleeper handle to the manager who owns that team. Reports
// label a team by owner and handle -- both stable -- rather than by the
// Sleeper team name, which the league changes week to week and so cannot be
// relied on to identify anyone.
//
// Keys are lowercased so a handle matches regardless of how it is cased in
// Sleeper; the displayed handle is whatever the caller passes.
type Owners map[string]string

// LeagueOwners builds the handle -> owner map from the league's managers
// (internal/league/managers.json), naming each owner by their short name —
// the same name keeper-locks.csv uses. A handle missing from there falls
// back to the bare handle in Label, which still identifies the team.
func LeagueOwners() (Owners, error) {
	ms, err := league.Managers()
	if err != nil {
		return nil, fmt.Errorf("draft: loading owners: %w", err)
	}
	return ownersFrom(ms), nil
}

func ownersFrom(ms []league.Manager) Owners {
	out := Owners{}
	for _, m := range ms {
		for _, a := range m.Sleeper {
			out[strings.ToLower(a.Handle)] = m.Display()
		}
	}
	return out
}

// Label renders a team label for a Sleeper handle: "Owner (handle)" when the
// owner is known, or the bare handle when it is not. The handle is printed as
// Sleeper reports it; the lookup is case-insensitive.
func (o Owners) Label(handle string) string {
	key := strings.ToLower(strings.TrimSpace(handle))
	if owner, ok := o[key]; ok && owner != "" {
		return fmt.Sprintf("%s (%s)", owner, handle)
	}
	return handle
}
