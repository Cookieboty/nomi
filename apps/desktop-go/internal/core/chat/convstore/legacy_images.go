package convstore

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
)

// ReconcileLegacyImages scans durable histories before deleting an old physical
// image alias. This protects old branches that predate the shared asset index.
// It deliberately does not read arbitrary filesystem paths or remote URLs.
func (s *Store) ReconcileLegacyImages() error {
	state, err := s.State()
	if err != nil {
		return err
	}
	skipped := 0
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
				if _, _, rerr := s.Assets().ResolveReference(info.ID, link); rerr != nil {
					// 解析不到只说明这张图没有可保护的实物：文件本来就不在，或者这个链接
					// 压根不是附件索引里的东西（老对话里把链接当例子写出来的很常见）。
					// 这不是删除的阻断条件——一次脏历史不该让所有会话都删不掉。
					if os.IsNotExist(rerr) || errors.Is(rerr, convassets.ErrNotFound) {
						skipped++
						continue
					}
					return rerr
				}
			}
		}
	}
	if skipped > 0 {
		log.Printf("[convstore] legacy image reconcile: %d links have no live image, skipped", skipped)
	}
	return nil
}
