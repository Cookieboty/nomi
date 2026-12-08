package convassets

import (
	"encoding/json"
	"strings"
)

// AssociateMessages adds provenance to existing owned refs without interpreting
// paths, fetching URLs, or changing immutable identity/content. First use wins.
func (s *Store) AssociateMessages(conversation string, messages []json.RawMessage) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err = s.check(conversation); err != nil {
		return err
	}
	refs := s.state.References[conversation]
	changed := false
	for _, raw := range messages {
		var m struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &m) != nil || m.ID == "" {
			continue
		}
		for i := range refs {
			if refs[i].MessageID != "" {
				continue
			}
			if strings.Contains(string(raw), refs[i].ID) || (strings.HasPrefix(refs[i].Source, "chat-asset://images/") && strings.Contains(string(raw), refs[i].Source)) {
				refs[i].MessageID = m.ID
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	s.state.References[conversation] = refs
	return s.save()
}
