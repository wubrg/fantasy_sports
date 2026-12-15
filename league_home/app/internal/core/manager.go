package core

import "leaguehome/internal/league"

// Manager is a real person who has owned a team in the league. The roster
// itself lives in internal/league (managers.json), the single source of
// truth for who owns what; core re-exports it so front ends need only core.
type Manager = league.Manager

// Managers returns every manager who has ever owned a team in the league,
// past and present.
func (s *Service) Managers() ([]Manager, error) {
	return league.Managers()
}

// ResolveManager finds the manager whose name, short name, or alias matches
// name (case-insensitive). See league.Resolve.
func ResolveManager(managers []Manager, name string) (Manager, bool) {
	return league.Resolve(managers, name)
}
