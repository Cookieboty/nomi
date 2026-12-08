package convstore

import (
	"encoding/json"
	"regexp"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
)

var originalImageRefs = regexp.MustCompile(`Original image attachments[^\]]*`)
var attachmentIDInNote = regexp.MustCompile(`: ([a-f0-9]{24})(?:;|$)`)

// ActiveImages derives live image inputs from durable messages, never from a
// summary's memory of pixels. Only references owned by this conversation count.
func (s *Store) ActiveImages(id string) ([]blm.ChatImage, error) {
	messages, err := s.Messages(id, 0)
	if err != nil {
		return nil, err
	}
	refs, err := s.Assets().List(id)
	if err != nil {
		return nil, err
	}
	owned := map[string]string{}
	for _, a := range refs {
		if a.Kind == "image" {
			owned[a.ID] = a.MIME
			if a.Source != "" {
				owned[a.Source] = a.MIME
			}
		}
	}
	start := 0
	for i, raw := range messages {
		var m struct {
			Origin string `json:"origin"`
		}
		_ = json.Unmarshal(raw, &m)
		if m.Origin == "compaction" {
			start = i + 1
		}
	}
	var out []blm.ChatImage
	seen := map[string]bool{}
	for _, raw := range messages[start:] {
		var m struct {
			Content string `json:"content"`
			Images  []struct {
				URL string `json:"url"`
			} `json:"images"`
		}
		_ = json.Unmarshal(raw, &m)
		for _, img := range m.Images {
			ref := img.URL
			if match := regexp.MustCompile(`^chat-asset://attachments/[^/]+/([a-f0-9]{24})$`).FindStringSubmatch(ref); match != nil {
				ref = match[1]
			}
			if mime, ok := owned[ref]; ok && !seen[ref] {
				seen[ref] = true
				out = append(out, blm.ChatImage{Mime: mime, Data: "conversation-attachment:" + ref})
			}
		}
		for _, note := range originalImageRefs.FindAllString(m.Content, -1) {
			for _, match := range attachmentIDInNote.FindAllStringSubmatch(note, -1) {
				ref := match[1]
				if mime, ok := owned[ref]; ok && !seen[ref] {
					seen[ref] = true
					out = append(out, blm.ChatImage{Mime: mime, Data: "conversation-attachment:" + ref})
				}
			}
		}
	}
	// Keep a bounded active window. Older originals remain discoverable via tools.
	if len(out) > 6 {
		out = out[len(out)-6:]
	}
	return out, nil
}
