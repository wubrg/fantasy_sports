package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"leaguehome/internal/sleeper"
)

// TestMembersDocIsCurrent fails when league_members.md's generated tables
// no longer match managers.json and history.json. Fix with `leaguectl docs`.
func TestMembersDocIsCurrent(t *testing.T) {
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			break
		}
		if filepath.Dir(dir) == dir {
			t.Skip("not in a checkout")
		}
		dir = filepath.Dir(dir)
	}
	doc, err := os.ReadFile(filepath.Join(dir, MembersDocPath))
	if err != nil {
		t.Fatal(err)
	}
	s := NewWithClient("123", sleeper.New())
	ms, _ := s.Managers()
	h, err := s.History()
	if err != nil {
		t.Fatal(err)
	}
	out, err := SyncMembersDoc(string(doc), MembersTables(ms, h))
	if err != nil {
		t.Fatal(err)
	}
	if out != string(doc) {
		t.Errorf("%s is out of date: run `leaguectl docs`", MembersDocPath)
	}
	if strings.Contains(string(doc), "@") {
		t.Errorf("%s contains an email address; the repo is public", MembersDocPath)
	}
}

func TestSyncMembersDoc(t *testing.T) {
	doc := "# Members\n\n" + beginMarker(membersSection) + "\nstale\n" + endMarker(membersSection) +
		"\n\nprose\n\n" + beginMarker(rolesSection) + "\n" + endMarker(rolesSection) + "\n"
	out, err := SyncMembersDoc(doc, MembersTables(
		[]Manager{{Name: "Zed", Active: true}, {Name: "Amy", Roles: []string{"League Manager"}, Active: true}, {Name: "Old Timer"}},
		History{Roles: []RoleYear{{Year: 2014, LeagueManager: "Amy"}}},
	))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"prose", "| Amy | - | League Manager |", "| Zed | - | - |", "Former members: Old Timer.", "| 2014 | Amy | - |"} {
		if !strings.Contains(out, want) {
			t.Errorf("synced doc missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "stale") {
		t.Error("old table content survived")
	}
	if strings.Index(out, "| Amy") > strings.Index(out, "| Zed") {
		t.Error("office holders should be listed first")
	}
	if _, err := SyncMembersDoc("# no markers\n", MembersTables(nil, History{})); err == nil {
		t.Error("missing markers should be an error")
	}
}
