package league

import "testing"

func TestManagersEmbeddedDataIsConsistent(t *testing.T) {
	ms, err := Managers()
	if err != nil {
		t.Fatal(err)
	}
	ids, users, handles, shorts := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	active := 0
	for _, m := range ms {
		if m.ID == "" || m.Name == "" {
			t.Errorf("manager missing id or name: %+v", m)
		}
		if ids[m.ID] {
			t.Errorf("duplicate id %q", m.ID)
		}
		ids[m.ID] = true
		if m.Short != "" {
			if shorts[m.Short] {
				t.Errorf("duplicate short name %q: keeper locks could not tell them apart", m.Short)
			}
			shorts[m.Short] = true
		}
		for _, a := range m.Sleeper {
			if users[a.UserID] || handles[a.Handle] {
				t.Errorf("sleeper account %+v listed twice", a)
			}
			users[a.UserID], handles[a.Handle] = true, true
		}
		if m.Active {
			active++
			if len(m.Sleeper) == 0 {
				t.Errorf("active manager %s has no Sleeper account", m.Name)
			}
		}
	}
	if active != 12 {
		t.Errorf("active managers = %d, want 12 (one per team)", active)
	}
}

func TestLookups(t *testing.T) {
	ms := []Manager{
		{ID: "chris-buschjost", Name: "Chris Buschjost", Aliases: []string{"Chris Bushjost"}},
		{ID: "bobby-jaegers", Name: "Bobby Jaegers", Short: "Bob",
			Sleeper: []SleeperAccount{{UserID: "442", Handle: "bjaegers90"}}},
	}

	if m, ok := Resolve(ms, "chris bushjost"); !ok || m.ID != "chris-buschjost" {
		t.Errorf("alias: got %+v, %v", m, ok)
	}
	if m, ok := Resolve(ms, "bob"); !ok || m.ID != "bobby-jaegers" {
		t.Errorf("short name: got %+v, %v", m, ok)
	}
	if _, ok := Resolve(ms, "nobody"); ok {
		t.Error("unknown name resolved")
	}
	if m, ok := BySleeperUser(ms, "442"); !ok || m.Display() != "Bob" {
		t.Errorf("user id: got %+v, %v", m, ok)
	}
	if m, ok := ByHandle(ms, "BJaegers90"); !ok || m.ID != "bobby-jaegers" {
		t.Errorf("handle: got %+v, %v", m, ok)
	}
	if got := ms[0].Display(); got != "Chris Buschjost" {
		t.Errorf("Display without short = %q", got)
	}
}
