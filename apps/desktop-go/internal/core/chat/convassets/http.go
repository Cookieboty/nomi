package convassets

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

var attachmentURL = regexp.MustCompile(`^chat-asset://attachments/([A-Za-z0-9_-]{1,128})/([a-f0-9]{24})$`)

func URL(conversation, id string) string {
	return "chat-asset://attachments/" + conversation + "/" + id
}
func (s *Store) Serve(w http.ResponseWriter, raw string) bool {
	if !strings.HasPrefix(raw, "chat-asset://attachments/") {
		return false
	}
	match := attachmentURL.FindStringSubmatch(raw)
	if match == nil {
		w.WriteHeader(404)
		return true
	}
	a, b, err := s.Read(match[1], match[2])
	if err != nil || a.Kind != "image" {
		w.WriteHeader(404)
		return true
	}
	w.Header().Set("Content-Type", a.MIME)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
	return true
}
