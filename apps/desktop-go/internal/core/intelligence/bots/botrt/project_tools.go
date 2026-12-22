package botrt

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/projects"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// ProjectSummariesOf returns valid project summaries for bots.
func ProjectSummariesOf(projs *projects.Store) []bots.ProjectSummary {
	return projectSummariesOf(projs)
}

func projectSummariesOf(projs *projects.Store) []bots.ProjectSummary {
	if projs == nil {
		return nil
	}
	views := projs.List()
	out := make([]bots.ProjectSummary, 0, len(views))
	for _, v := range views {
		roots := projs.Roots(v.ID)
		if roots.Empty() {
			continue
		}
		out = append(out, bots.ProjectSummary{
			ID:      v.ID,
			Name:    v.Name,
			Primary: roots.Primary,
			Folders: roots.Extra,
		})
	}
	return out
}

// RegisterProjectTools registers nomi_list_projects on the tool registry.
func RegisterProjectTools(r tools.Registry, projs *projects.Store) {
	registerProjectTools(r, projs)
}

func registerProjectTools(r tools.Registry, projs *projects.Store) {
	if r == nil || projs == nil {
		return
	}
	rawSchema, err := u.ParseString(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{},"additionalProperties":false}`)
	if err != nil {
		return
	}
	schema, ok := rawSchema.(*u.Obj)
	if !ok {
		return
	}
	def := tools.Definition{
		Name:           "nomi_list_projects",
		Description:    "列出 Nomi 中当前已添加且目录有效的本地项目（id、名称、主目录 Primary、附加目录 Folders）。当用户提及某个项目或需要确认工程本地路径时调用，不要向用户索要已知项目路径。",
		Input:          schema,
		ReadOnly:       true,
		DangerousUnset: true,
		Execute: func(context.Context, any, tools.ExecContext) (any, error) {
			list := projectSummariesOf(projs)
			items := make([]any, 0, len(list))
			for _, p := range list {
				folders := make([]any, 0, len(p.Folders))
				for _, f := range p.Folders {
					folders = append(folders, f)
				}
				items = append(items, u.NewObj(
					"id", p.ID,
					"name", p.Name,
					"primary", p.Primary,
					"folders", folders,
				))
			}
			return u.NewObj("ok", true, "data", u.NewObj("projects", items)), nil
		},
	}
	r.Register(igtools.WithGate(def))
}
