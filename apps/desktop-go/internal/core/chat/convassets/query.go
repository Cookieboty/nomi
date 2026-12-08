package convassets

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// Query binds pagination to a deterministic owned-reference snapshot. If writes
// change that snapshot, restart explicitly rather than skipping/repeating rows.
func (s *Store) Query(conversation string, input *u.Obj) (any, error) {
	refs, err := s.List(conversation)
	if err != nil {
		return nil, err
	}
	kind, source, message := "", "", ""
	limit := 20
	since, until := float64(0), float64(0)
	cursor := ""
	if input != nil {
		kind, _ = input.Get("kind").(string)
		source, _ = input.Get("source").(string)
		message, _ = input.Get("message_id").(string)
		cursor, _ = input.Get("cursor").(string)
		since, _ = input.Get("since").(float64)
		until, _ = input.Get("until").(float64)
		if n, ok := input.Get("limit").(float64); ok {
			limit = int(n)
		}
	}
	if limit < 1 || limit > 100 || (kind != "" && kind != "image" && kind != "file") {
		return nil, errors.New("invalid_attachment_query")
	}
	filtered := []Attachment{}
	for _, a := range refs {
		if (kind == "" || a.Kind == kind) && (source == "" || a.Source == source) && (message == "" || a.MessageID == message) && (since == 0 || float64(a.CreatedAt) >= since) && (until == 0 || float64(a.CreatedAt) <= until) {
			filtered = append(filtered, a)
		}
	}
	raw, _ := json.Marshal(filtered)
	hash := digest(append([]byte(conversation+"\x00"), raw...))
	offset := 0
	if cursor != "" {
		parts := strings.Split(cursor, ":")
		if len(parts) != 2 || parts[0] != hash {
			return nil, errors.New("attachment_query_changed: restart pagination")
		}
		offset, err = strconv.Atoi(parts[1])
		if err != nil || offset < 0 || offset > len(filtered) {
			return nil, errors.New("invalid_attachment_cursor")
		}
	}
	end := min(len(filtered), offset+limit)
	next := ""
	if end < len(filtered) {
		next = fmt.Sprintf("%s:%d", hash, end)
	}
	return map[string]any{"attachments": filtered[offset:end], "nextCursor": next, "total": len(filtered), "timeUnit": "unix_milliseconds"}, nil
}
