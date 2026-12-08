package convstore

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
)

// ReconcileLegacyImages scans durable histories before deleting an old physical
// image alias. This protects old branches that predate the shared asset index.
// It deliberately does not read arbitrary filesystem paths or remote URLs.
func (s *Store) ReconcileLegacyImages() error {
	state, err := s.State()
	if err != nil {
		return err
	}
	for _, meta := range state.Conversations {
		var info struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(meta, &info) != nil {
			return ErrBadMessage
		}
		messages, err := s.Messages(info.ID, 0)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return err
		}
		for _, raw := range messages {
			var msg struct {
				Content string `json:"content"`
				Images  []struct {
					URL string `json:"url"`
				} `json:"images"`
			}
			if err = json.Unmarshal(raw, &msg); err != nil {
				return err
			}
			links := legacyImageLink.FindAllString(string(raw), -1)
			for _, img := range msg.Images {
				if strings.HasPrefix(img.URL, "chat-asset://images/") {
					links = append(links, img.URL)
				}
			}
			for _, link := range links {
				if _, _, err = s.Assets().ResolveReference(info.ID, link); err != nil {
					if os.IsNotExist(err) {
						continue
					}
					return err
				}
			}
		}
	}
	return nil
}
