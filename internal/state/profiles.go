package state

import (
	"slices"

	"yurt/internal/paths"
)

// ProfileFiles previews names without reading inactive contents or changing
// timestamps. Locked vault members are unknown until the vault is unlocked.
func (s *Store) ProfileFiles(name string) []string {
	rules := paths.NewIgnore(s.Profiles.Rules[name])
	var files []string
	add := func(local string) {
		if s.M.IsSystem(local) == s.System && rules.Match(s.IgnoreRel(local), false) {
			files = append(files, s.M.Short(local))
		}
	}
	s.walkRepository(func(e Entry) {
		if e.Status != Broken {
			add(e.Local)
		}
	})
	for local := range s.vault {
		add(local)
	}
	slices.Sort(files)
	return slices.Compact(files)
}
