package core

import (
	"fmt"
	"sort"
	"strings"
)

// MembersDocPath is league_members.md's path inside a checkout.
const MembersDocPath = "leagues/hit_or_miss/league_members.md"

// The members doc is hand-written prose around tables generated from the
// data: the member list from internal/league/managers.json and the roles
// history from data/history.json. Each generated table sits between a pair
// of markers; everything outside them is left as written.
const (
	membersSection = "members"
	rolesSection   = "roles-history"
)

func beginMarker(name string) string {
	return fmt.Sprintf("<!-- BEGIN GENERATED %s: edit internal/league/managers.json or data/history.json and run `leaguectl docs` -->", name)
}

func endMarker(name string) string { return fmt.Sprintf("<!-- END GENERATED %s -->", name) }

// MembersTables renders the generated sections of the members doc.
func MembersTables(managers []Manager, h History) map[string]string {
	return map[string]string{
		membersSection: membersTable(managers),
		rolesSection:   rolesTable(h.Roles),
	}
}

func membersTable(managers []Manager) string {
	var active, former []Manager
	for _, m := range managers {
		if m.Active {
			active = append(active, m)
		} else {
			former = append(former, m)
		}
	}
	// Office holders first, in the order the doc describes the offices,
	// then everyone else alphabetically.
	office := func(m Manager) int {
		for i, r := range []string{"League Manager", "VP of League Management", "League Ambassador"} {
			for _, mr := range m.Roles {
				if mr == r {
					return i
				}
			}
		}
		if len(m.Roles) > 0 {
			return 3
		}
		return 4
	}
	sort.SliceStable(active, func(i, j int) bool {
		if a, b := office(active[i]), office(active[j]); a != b {
			return a < b
		}
		return active[i].Name < active[j].Name
	})
	sort.SliceStable(former, func(i, j int) bool { return former[i].Name < former[j].Name })

	var b strings.Builder
	b.WriteString("| Name | Sleeper | Position |\n|---|---|:---:|\n")
	for _, m := range active {
		handles := make([]string, len(m.Sleeper))
		for i, a := range m.Sleeper {
			handles[i] = "`" + a.Handle + "`"
		}
		fmt.Fprintf(&b, "| %s | %s | %s |\n", m.Name, orDash(strings.Join(handles, ", ")), orDash(strings.Join(m.Roles, ", ")))
	}
	if len(former) > 0 {
		names := make([]string, len(former))
		for i, m := range former {
			names[i] = m.Name
		}
		fmt.Fprintf(&b, "\nFormer members: %s.\n", strings.Join(names, ", "))
	}
	return b.String()
}

func rolesTable(roles []RoleYear) string {
	var b strings.Builder
	b.WriteString("| Year | League Manager | Money Collector | League Ambassador | Poll Master | Bookie | VP |\n")
	b.WriteString("|:---:|:---:|:---:|:---:|:---:|:---:|:---:|\n")
	for _, r := range roles {
		fmt.Fprintf(&b, "| %d | %s | %s | %s | %s | %s | %s |\n", r.Year,
			orDash(r.LeagueManager), orDash(r.MoneyCollector), orDash(r.LeagueAmbassador),
			orDash(r.PollMaster), orDash(r.Bookie), orDash(r.VP))
	}
	return b.String()
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// SyncMembersDoc replaces each generated section of doc with its table and
// returns the result. A section whose markers are missing is an error
// rather than silently skipped, since that table would then drift.
func SyncMembersDoc(doc string, tables map[string]string) (string, error) {
	for _, name := range []string{membersSection, rolesSection} {
		begin, end := beginMarker(name), endMarker(name)
		i := strings.Index(doc, begin)
		j := strings.Index(doc, end)
		if i < 0 || j < i {
			return "", fmt.Errorf("core: members doc is missing the %q markers:\n%s\n...\n%s", name, begin, end)
		}
		doc = doc[:i] + begin + "\n" + tables[name] + doc[j:]
	}
	return doc, nil
}
