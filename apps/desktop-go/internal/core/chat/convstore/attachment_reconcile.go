package convstore

import (
	"encoding/json"
	"errors"
	"html"
	"regexp"
	"strings"
)

var attachedFileBlock = regexp.MustCompile(`<attached-file name="([^"]*)"(?: path="([^"]*)")?\s*(?:/>|>\n?([\s\S]*?)\n?</attached-file>)`)
var legacyImageLink = regexp.MustCompile(`chat-asset://images/[A-Za-z0-9._-]+\.(?:png|jpg|jpeg|gif|webp)`)

// ReconcileAttachments migrates only embedded bytes and application-owned images.
// A legacy path-only attachment cannot be called a complete snapshot: the source
// may have changed or disappeared, and historical text does not grant path access.
func (s *Store) ReconcileAttachments(id string, messages []json.RawMessage) error {
	for _, raw := range messages {
		var m struct {
			ID      string `json:"id"`
			Content string `json:"content"`
			Images  []struct {
				URL string `json:"url"`
			} `json:"images"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return err
		}
		for _, part := range attachedFileBlock.FindAllStringSubmatch(m.Content, -1) {
			path := html.UnescapeString(part[2])
			if strings.HasPrefix(path, "attachment:") {
				if _, _, err := s.Assets().Read(id, strings.TrimPrefix(path, "attachment:")); err != nil {
					return err
				}
				continue
			}
			if !strings.Contains(part[0], "</attached-file>") {
				return errors.New("legacy_attachment_original_unavailable: " + part[1])
			}
			body := strings.ReplaceAll(part[3], `<\/attached-file>`, `</attached-file>`)
			if _, err := s.Assets().Import(id, "", html.UnescapeString(part[1]), "legacy-inline", []byte(body)); err != nil {
				return err
			}
		}
		links := legacyImageLink.FindAllString(string(raw), -1)
		for _, im := range m.Images {
			if im.URL != "" {
				links = append(links, im.URL)
			}
		}
		for _, url := range links {
			if strings.HasPrefix(url, "data:") {
				return errors.New("legacy_image_original_unavailable")
			}
			if _, _, err := s.Assets().ResolveReference(id, url); err != nil {
				return err
			}
		}
	}
	return s.Assets().AssociateMessages(id, messages)
}
