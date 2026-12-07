package extensions

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/extensions/plugins"
)

func (s *Service) initPlugins() {
	root := s.d.PluginsRoot
	if root == "" {
		if s.d.SkillsRoot != "" {
			root = filepath.Join(filepath.Dir(s.d.SkillsRoot), "plugins")
		} else {
			root = filepath.Join(s.d.Root, "plugins")
		}
	}
	s.plugins = plugins.New(plugins.Deps{
		Root:   root,
		Locale: i18n.Locale,
		PickFolder: func(title string) string {
			if s.d.Ports == nil {
				return ""
			}
			dir, _ := s.d.Ports.PickDirectory(context.Background(), title, "")
			return dir
		},
		Logger:   s.d.Logger,
		OnChange: func() { s.publish("ext.changed", nil) },
	})
}

// Plugins 返回插件市场与三方供应商插件服务。
func (s *Service) Plugins() *plugins.Service {
	return s.plugins
}

func readAll(f *os.File) ([]byte, error) {
	var b bytes.Buffer
	_, err := b.ReadFrom(f)
	return b.Bytes(), err
}

var (
	feNotFound = regexp.MustCompile(`(?i)ENOENT|not found|spawn`)
	feConn     = regexp.MustCompile(`(?i)ECONNREFUSED|fetch failed|ENOTFOUND`)
	feAuth     = regexp.MustCompile(`(?i)401|403|unauthori[sz]ed`)
	feTimeout  = regexp.MustCompile(`(?i)timeout|timed out`)
)

func friendlyKnown(err error) bool {
	m := err.Error()
	return feConn.MatchString(m) || feAuth.MatchString(m) || feTimeout.MatchString(m)
}

func FriendlyError(err error) string {
	m := err.Error()
	switch {
	case feNotFound.MatchString(m):
		return T("electron.common.failed-to-start-command-not-found-make-sure", deps.Slice0(m, 120))
	case feConn.MatchString(m):
		return T("electron.common.can-t-reach-the-server", deps.Slice0(m, 120))
	case feAuth.MatchString(m):
		return T("electron.common.the-server-refused-access-check-the-token-authorization")
	case feTimeout.MatchString(m):
		return T("electron.common.connection-timed-out")
	}
	return deps.Slice0(m, 200)
}
