package delegate

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// DefaultAuthenticatedRunner returns the highest-priority installed delegate CLI
// that has an authenticated official account, local terminal login, or third-party model.
// It returns nil when no authenticated CLI is available.
func (s *Service) DefaultAuthenticatedRunner() *ResolvedRunner {
	if s == nil {
		return nil
	}
	installed := s.Installed()
	if len(installed) == 0 {
		return nil
	}
	s.mu.Lock()
	settings := s.settings.Clone()
	s.mu.Unlock()

	var candidates []string
	if defaults, _ := settings.Get("defaults").(*util.Obj); defaults != nil {
		if c := ResolveDelegateCli(defaults.Get("coding")); c != "" && contains(installed, c) {
			candidates = append(candidates, c)
		}
	}
	for _, c := range installed {
		if !contains(candidates, c) {
			candidates = append(candidates, c)
		}
	}
	for _, c := range candidates {
		if builtin.WithAccounts(c) && s.hasOfficialFor(c) {
			return &ResolvedRunner{
				Cli:       c,
				Source:    "official",
				AccountID: s.defaultOfficialIDFor(c),
				Model:     s.preselectedModelFor(c, "official"),
			}
		}
		if (builtin.WithAccounts(c) || builtin.LocalOnly(c)) && s.hasLocalLoginFor(c) {
			return &ResolvedRunner{
				Cli:    c,
				Source: "local",
				Model:  s.preselectedModelFor(c, "local"),
			}
		}
		if tp := s.thirdPartyMainFor(c); tp != "" {
			return &ResolvedRunner{
				Cli:    c,
				Source: "thirdParty",
				Model:  tp,
			}
		}
	}
	return nil
}
