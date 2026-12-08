package convstore

import "encoding/json"

func (s *Store) ConversationForTab(tabID string) (string, error) {
	state, err := s.State()
	if err != nil {
		return "", err
	}
	for _, raw := range state.Conversations {
		var meta struct {
			ID    string `json:"id"`
			TabID string `json:"tabId"`
		}
		if json.Unmarshal(raw, &meta) == nil && meta.TabID == tabID {
			return meta.ID, nil
		}
	}
	return "", ErrNotFound
}
