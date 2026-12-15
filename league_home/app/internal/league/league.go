// Package league holds the Hit or Miss league's roster of managers: the one
// place a real person is tied to their Sleeper account, their full name, and
// the short name the league calls them by.
//
// Everything that needs to say who owns a team reads it from here — the core
// data layer, the draft room, and the season reviews — so a new member, a
// renamed handle, or a spelling fix is made once, in managers.json.
package league

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed managers.json
var managersJSON []byte

// SleeperAccount is one Sleeper login a manager has played under. UserID is
// what rosters reference (owner_id) and never changes; Handle is the display
// name, which the user can change, kept for matching the places that only
// carry a handle.
type SleeperAccount struct {
	UserID string `json:"user_id"`
	Handle string `json:"handle"`
}

// Manager is a real person who has owned a team in the league at some
// point, kept stable across seasons so Sleeper data and locally-curated
// history can be joined to the same identity even as Sleeper handles and
// team names change year to year.
type Manager struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Short is what the league calls them ("Bob", not "Bobby Jaegers"). The
	// draft room's keeper-locks.csv names owners this way. Empty for former
	// managers nobody needs a short name for; see Display.
	Short   string   `json:"short,omitempty"`
	Aliases []string `json:"aliases,omitempty"`
	// Roles are the league offices the manager holds now (see
	// league_members.md). Past holders are in history.json's roles table.
	Roles   []string         `json:"roles,omitempty"`
	Active  bool             `json:"active"`
	Sleeper []SleeperAccount `json:"sleeper,omitempty"`
}

// Display returns the short name, falling back to the full name.
func (m Manager) Display() string {
	if m.Short != "" {
		return m.Short
	}
	return m.Name
}

// Managers returns every manager who has ever owned a team in the league,
// past and present.
func Managers() ([]Manager, error) {
	var ms []Manager
	if err := json.Unmarshal(managersJSON, &ms); err != nil {
		return nil, fmt.Errorf("league: parsing managers.json: %w", err)
	}
	return ms, nil
}

// Resolve finds the manager whose name, short name, or alias matches name
// (case-insensitive), for normalizing the spelling variants found across
// history.json and hand-maintained files. It does not split multi-winner
// fields like "Sam Wieberg / Dakota Graham" — callers with those need to
// split on " / " first.
func Resolve(ms []Manager, name string) (Manager, bool) {
	name = strings.TrimSpace(name)
	for _, m := range ms {
		if strings.EqualFold(m.Name, name) || (m.Short != "" && strings.EqualFold(m.Short, name)) {
			return m, true
		}
		for _, a := range m.Aliases {
			if strings.EqualFold(a, name) {
				return m, true
			}
		}
	}
	return Manager{}, false
}

// BySleeperUser finds the manager who owns a Sleeper user ID.
func BySleeperUser(ms []Manager, userID string) (Manager, bool) {
	for _, m := range ms {
		for _, a := range m.Sleeper {
			if a.UserID == userID {
				return m, true
			}
		}
	}
	return Manager{}, false
}

// ByHandle finds the manager who plays under a Sleeper handle,
// case-insensitively.
func ByHandle(ms []Manager, handle string) (Manager, bool) {
	handle = strings.TrimSpace(handle)
	for _, m := range ms {
		for _, a := range m.Sleeper {
			if strings.EqualFold(a.Handle, handle) {
				return m, true
			}
		}
	}
	return Manager{}, false
}
