package draft

import (
	"testing"

	"leaguehome/internal/league"
)

func TestOwnersFromManagers(t *testing.T) {
	owners := ownersFrom([]league.Manager{
		{Name: "Bobby Jaegers", Short: "Bob", Sleeper: []league.SleeperAccount{{UserID: "1", Handle: "bjaegers90"}}},
		{Name: "Brandon", Sleeper: []league.SleeperAccount{{UserID: "2", Handle: "Brandon1701"}}},
		{Name: "Dan Felty"}, // former manager, no Sleeper account
	})
	if len(owners) != 2 {
		t.Fatalf("owners = %v, want two handles", owners)
	}
	if owners["bjaegers90"] != "Bob" {
		t.Errorf("short name not used: %v", owners)
	}
	if owners["brandon1701"] != "Brandon" {
		t.Errorf("handle not lowercased or name not used: %v", owners)
	}
}

func TestLeagueOwnersCoversKeeperLockNames(t *testing.T) {
	owners, err := LeagueOwners()
	if err != nil {
		t.Fatal(err)
	}
	if owners["smallville07"] != "Ben" || owners["wubrg222"] != "Adam" {
		t.Errorf("league owners missing expected handles: %v", owners)
	}
}

func TestOwnersLabel(t *testing.T) {
	owners := Owners{"smallville07": "Ben"}

	// Known owner, and the displayed handle keeps its original casing even
	// though the lookup is case-insensitive.
	if got := owners.Label("Smallville07"); got != "Ben (Smallville07)" {
		t.Errorf("Label(known) = %q, want %q", got, "Ben (Smallville07)")
	}
	// Unknown handle falls back to the bare handle, which still identifies
	// the team.
	if got := owners.Label("newguy99"); got != "newguy99" {
		t.Errorf("Label(unknown) = %q, want newguy99", got)
	}
}
