package convassets

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	dparse "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop/parse"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// ReadText parses only an owned, hash-verified snapshot. The source path is never
// reopened, and revocation is rechecked after parsing before publishing content.
func (s *Store) ReadText(ctx context.Context, conversation, id string, offset, limit int, pages string) (any, error) {
	a, b, err := s.Read(conversation, id)
	if err != nil {
		return nil, err
	}
	if a.Kind == "image" {
		return nil, errors.New("attachment_not_text")
	}
	text := string(b)
	var pageTexts []string
	if !utf8.Valid(b) || strings.ContainsRune(text, 0) || dparse.DocExts[dparse.ExtOf(a.Name)] {
		if !dparse.IsSupported(a.Name) {
			return nil, errors.New("attachment_not_text")
		}
		p, err := s.Materialize(conversation, id)
		if err != nil {
			return nil, err
		}
		r := dparse.ParseFile(p, dparse.ParseOptions{MaxBytes: MaxBytes})
		if !r.OK {
			return nil, fmt.Errorf("attachment_parse_%s: %s", r.Code, r.Message)
		}
		text, pageTexts = r.Text, r.PageTexts
	}
	if pages != "" {
		if len(pageTexts) == 0 {
			return nil, errors.New("pages_unsupported")
		}
		selected, err := selectPages(pages, len(pageTexts))
		if err != nil {
			return nil, err
		}
		var parts []string
		for _, n := range selected {
			parts = append(parts, fmt.Sprintf("--- Page %d ---\n%s", n, pageTexts[n-1]))
		}
		text = strings.Join(parts, "\n\n")
	}
	total := u.UTF16Len(text)
	if offset < 0 || offset > total || limit < 1 || limit > 60000 {
		return nil, errors.New("invalid_attachment_range")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if _, _, err = s.Read(conversation, id); err != nil {
		return nil, err
	}
	slice := u.UTF16Slice0(text[u.UTF16Prefix(text, offset):], limit)
	end := offset + u.UTF16Len(slice)
	return map[string]any{"attachment": a, "text": "<file_content>\n" + slice + "\n</file_content>", "offset": offset, "nextOffset": end, "total": total, "offsetUnit": "utf16", "truncated": end < total, "pages": len(pageTexts)}, nil
}
func selectPages(input string, total int) ([]int, error) {
	var out []int
	seen := map[int]bool{}
	for _, part := range strings.Split(input, ",") {
		bounds := strings.Split(strings.TrimSpace(part), "-")
		if len(bounds) > 2 {
			return nil, errors.New("invalid_pages")
		}
		a, err := strconv.Atoi(strings.TrimSpace(bounds[0]))
		if err != nil || a < 1 || a > total {
			return nil, errors.New("invalid_pages")
		}
		b := a
		if len(bounds) == 2 {
			b, err = strconv.Atoi(strings.TrimSpace(bounds[1]))
			if err != nil || b < a || b > total {
				return nil, errors.New("invalid_pages")
			}
		}
		for n := a; n <= b; n++ {
			if !seen[n] {
				out = append(out, n)
				seen[n] = true
			}
		}
	}
	return out, nil
}
