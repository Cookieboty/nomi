package extensions

import (
	"errors"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
)

func (s *Service) rewrapToolsLocked(e *McpServerEntry) {
	if s.registry == nil || e == nil {
		return
	}
	for _, t := range s.live[e.ID].Tools {
		if def, ok := s.rawTools[t.Name]; ok {
			s.registry.Register(s.withConfirm(def, e.ID, e.Name, e.Trust, e.Transport == "stdio"))
		}
	}
}

// SetTrustBatch 批量修改多个用户配置 MCP 服务器的调用确认策略；已连接的服务器仅原地重包工具，不重连。
func (s *Service) SetTrustBatch(ids []string, trust string) (int, error) {
	if trust != "ask" && trust != "read-auto" && trust != "auto" {
		return 0, errors.New("invalid trust mode")
	}
	if len(ids) == 0 {
		return 0, nil
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			want[trimmed] = true
		}
	}
	s.mu.Lock()
	updated := 0
	for _, srv := range s.servers {
		if srv == nil || !want[srv.ID] {
			continue
		}
		if srv.Trust != trust {
			srv.Trust = trust
			if srv.Enabled && s.live[srv.ID].Status == "connected" {
				s.rewrapToolsLocked(srv)
			}
		}
		updated++
	}
	if updated > 0 {
		s.saveServers()
		s.audit("mcp_set_trust_batch", deps.O("count", updated, "trust", trust), "user", "ok", "settings", 0)
		s.changed()
	}
	s.mu.Unlock()
	return updated, nil
}
