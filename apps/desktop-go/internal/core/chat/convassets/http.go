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
	return s.ServeRequest(w, nil, raw)
}

func (s *Store) ServeRequest(w http.ResponseWriter, req *http.Request, raw string) bool {
	if !strings.HasPrefix(raw, "chat-asset://attachments/") {
		return false
	}
	match := attachmentURL.FindStringSubmatch(raw)
	if match == nil {
		w.WriteHeader(404)
		return true
	}
	// 在同一把文件锁内校验引用、处理 ETag 和读取对象，避免每个图片请求重复加载索引。
	unlock, err := s.lock()
	if err != nil {
		w.WriteHeader(404)
		return true
	}
	if err := s.check(match[1]); err != nil {
		unlock()
		w.WriteHeader(404)
		return true
	}
	var a Attachment
	found := false
	for _, candidate := range s.state.References[match[1]] {
		if candidate.ID == match[2] {
			a = candidate
			found = true
			break
		}
	}
	if !found || a.Kind != "image" {
		unlock()
		w.WriteHeader(404)
		return true
	}
	etag := `"` + a.SHA256 + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if req != nil && req.Header.Get("If-None-Match") == etag {
		unlock()
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	b, err := s.readLocked(a)
	unlock()
	if err != nil {
		w.WriteHeader(404)
		return true
	}
	w.Header().Set("Content-Type", a.MIME)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	_, _ = w.Write(b)
	return true
}
