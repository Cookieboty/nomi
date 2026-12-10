package codinghandlers

// project.*：项目（core/projects）。文件夹的校验在 projects.Store 里（Check = 工作区根规则）。

import (
	"context"
	"errors"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/projects"
)

// projectErr：存储层的错误 → 契约错误码
func projectErr(err error) error {
	if errors.Is(err, projects.ErrNotFound) {
		return &contract.Error{Code: "PROJECT_NOT_FOUND", Message: err.Error()}
	}
	var fe *projects.FolderError
	if errors.As(err, &fe) {
		msg := fe.Reason
		if other, ok := strings.CutPrefix(fe.Reason, "nested:"); ok {
			msg = i18n.T("electron.common.project-folder-nested", fe.Dir, other)
		} else if fe.Dir != "" {
			msg = i18n.T("electron.common.project-folder-denied", fe.Dir, fe.Reason)
		}
		return &contract.Error{Code: "PROJECT_FOLDER_DENIED", Message: msg}
	}
	if errors.Is(err, projects.ErrInvalidRulePath) ||
		errors.Is(err, projects.ErrInvalidSkillDir) ||
		errors.Is(err, projects.ErrInvalidSkillName) ||
		errors.Is(err, projects.ErrSkillExists) ||
		errors.Is(err, projects.ErrConfigTooLarge) ||
		errors.Is(err, projects.ErrPathEscape) {
		return &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
	}
	return err
}

func projectFoldersOrEmpty(folders []string) []string {
	if folders == nil {
		return []string{}
	}
	return folders
}

func optColor(c string) *string {
	if c == "" {
		return nil
	}
	return &c
}

func toProjectListItem(v projects.View) gen.ProjectListOutputItem {
	return gen.ProjectListOutputItem{
		Id:        v.ID,
		Name:      v.Name,
		Primary:   v.Primary,
		Folders:   projectFoldersOrEmpty(v.Folders),
		Missing:   v.Missing,
		Color:     optColor(v.Color),
		CreatedAt: float64(v.CreatedAt),
		UpdatedAt: float64(v.UpdatedAt),
	}
}

func toProjectCreateOutput(v projects.View) gen.ProjectCreateOutput {
	return gen.ProjectCreateOutput{
		Id:        v.ID,
		Name:      v.Name,
		Primary:   v.Primary,
		Folders:   projectFoldersOrEmpty(v.Folders),
		Missing:   v.Missing,
		Color:     optColor(v.Color),
		CreatedAt: float64(v.CreatedAt),
		UpdatedAt: float64(v.UpdatedAt),
	}
}

func toProjectUpdateOutput(v projects.View) gen.ProjectUpdateOutput {
	return gen.ProjectUpdateOutput{
		Id:        v.ID,
		Name:      v.Name,
		Primary:   v.Primary,
		Folders:   projectFoldersOrEmpty(v.Folders),
		Missing:   v.Missing,
		Color:     optColor(v.Color),
		CreatedAt: float64(v.CreatedAt),
		UpdatedAt: float64(v.UpdatedAt),
	}
}

// RegisterProjects：s 为 nil 时不注册（过程由 procs 补成 UNAVAILABLE）
func RegisterProjects(r *contract.Router, s *projects.Store) {
	if s == nil {
		return
	}
	contract.CallTyped(r, gen.ProcProjectList, func(context.Context, contract.Caller, gen.ProjectListInputT) (gen.ProjectListOutputT, error) {
		views := s.List()
		out := make([]gen.ProjectListOutputItem, 0, len(views))
		for _, v := range views {
			out = append(out, toProjectListItem(v))
		}
		return out, nil
	})
	contract.CallTyped(r, gen.ProcProjectCreate, func(_ context.Context, _ contract.Caller, in gen.ProjectCreateInput) (gen.ProjectCreateOutput, error) {
		name := ""
		if in.Name != nil {
			name = *in.Name
		}
		color := ""
		if in.Color != nil {
			color = *in.Color
		}
		v, err := s.CreateWithColor(name, in.Primary, in.Folders, color)
		if err != nil {
			return gen.ProjectCreateOutput{}, projectErr(err)
		}
		return toProjectCreateOutput(v), nil
	})
	contract.CallTyped(r, gen.ProcProjectUpdate, func(_ context.Context, _ contract.Caller, in gen.ProjectUpdateInput) (gen.ProjectUpdateOutput, error) {
		v, err := s.UpdateWithColor(in.Id, in.Name, in.Primary, in.Folders, in.Folders != nil, in.Color)
		if err != nil {
			return gen.ProjectUpdateOutput{}, projectErr(err)
		}
		return toProjectUpdateOutput(v), nil
	})
	contract.CallTyped(r, gen.ProcProjectRemove, func(_ context.Context, _ contract.Caller, in gen.ProjectRemoveInput) (gen.ProjectRemoveOutputT, error) {
		if err := s.Remove(in.Id); err != nil {
			return nil, projectErr(err)
		}
		return nil, nil
	})
	contract.CallTyped(r, gen.ProcProjectRulesList, func(_ context.Context, _ contract.Caller, in gen.ProjectRulesListInputT) (gen.ProjectRulesListOutputT, error) {
		items, err := s.ListRules(in.ProjectId)
		if err != nil {
			return nil, projectErr(err)
		}
		out := make([]gen.ProjectRulesListOutputItem, 0, len(items))
		for _, item := range items {
			var updated *int64
			if item.UpdatedAt > 0 {
				ts := item.UpdatedAt
				updated = &ts
			}
			out = append(out, gen.ProjectRulesListOutputItem{
				Path:      item.Path,
				Exists:    item.Exists,
				Size:      item.Size,
				UpdatedAt: updated,
			})
		}
		return out, nil
	})
	contract.CallTyped(r, gen.ProcProjectRuleRead, func(_ context.Context, _ contract.Caller, in gen.ProjectRuleReadInputT) (gen.ProjectRuleReadOutputT, error) {
		res, err := s.ReadRule(in.ProjectId, in.Path)
		if err != nil {
			return gen.ProjectRuleReadOutputT{}, projectErr(err)
		}
		return gen.ProjectRuleReadOutputT{Path: res.Path, Exists: res.Exists, Content: res.Content}, nil
	})
	contract.CallTyped(r, gen.ProcProjectRuleWrite, func(_ context.Context, _ contract.Caller, in gen.ProjectRuleWriteInputT) (gen.ProjectRuleWriteOutputT, error) {
		if err := s.WriteRule(in.ProjectId, in.Path, in.Content); err != nil {
			return gen.ProjectRuleWriteOutputT{}, projectErr(err)
		}
		return gen.ProjectRuleWriteOutputT{Ok: true}, nil
	})
	contract.CallTyped(r, gen.ProcProjectRuleDelete, func(_ context.Context, _ contract.Caller, in gen.ProjectRuleDeleteInputT) (gen.ProjectRuleDeleteOutputT, error) {
		if err := s.DeleteRule(in.ProjectId, in.Path); err != nil {
			return gen.ProjectRuleDeleteOutputT{}, projectErr(err)
		}
		return gen.ProjectRuleDeleteOutputT{Ok: true}, nil
	})
	contract.CallTyped(r, gen.ProcProjectSkillsList, func(_ context.Context, _ contract.Caller, in gen.ProjectSkillsListInputT) (gen.ProjectSkillsListOutputT, error) {
		items, err := s.ListSkills(in.ProjectId)
		if err != nil {
			return nil, projectErr(err)
		}
		out := make([]gen.ProjectSkillsListOutputItem, 0, len(items))
		for _, item := range items {
			var ver *string
			if item.Version != "" {
				v := item.Version
				ver = &v
			}
			out = append(out, gen.ProjectSkillsListOutputItem{
				ScopeDir:    item.ScopeDir,
				Name:        item.Name,
				Description: item.Description,
				Version:     ver,
				Path:        item.Path,
				FileCount:   int64(item.FileCount),
			})
		}
		return out, nil
	})
	contract.CallTyped(r, gen.ProcProjectSkillRead, func(_ context.Context, _ contract.Caller, in gen.ProjectSkillReadInputT) (gen.ProjectSkillReadOutputT, error) {
		doc, err := s.ReadSkill(in.ProjectId, in.ScopeDir, in.Name)
		if err != nil {
			return gen.ProjectSkillReadOutputT{}, projectErr(err)
		}
		var ver *string
		if doc.Meta.Version != "" {
			v := doc.Meta.Version
			ver = &v
		}
		return gen.ProjectSkillReadOutputT{
			ScopeDir: doc.ScopeDir,
			Meta: gen.ProjectSkillReadOutputMeta{
				Name:        doc.Meta.Name,
				Description: doc.Meta.Description,
				Version:     ver,
			},
			Body:  doc.Body,
			Files: contract.NonNilSlice(doc.Files),
		}, nil
	})
	contract.CallTyped(r, gen.ProcProjectSkillSave, func(_ context.Context, _ contract.Caller, in gen.ProjectSkillSaveInputT) (gen.ProjectSkillSaveOutputT, error) {
		desc := ""
		if in.Meta.Description != nil {
			desc = *in.Meta.Description
		}
		ver := ""
		if in.Meta.Version != nil {
			ver = *in.Meta.Version
		}
		orig := ""
		if in.OriginalName != nil {
			orig = *in.OriginalName
		}
		saved, err := s.SaveSkill(in.ProjectId, in.ScopeDir, projects.SkillMeta{
			Name:        in.Meta.Name,
			Description: desc,
			Version:     ver,
		}, in.Body, orig)
		if err != nil {
			return gen.ProjectSkillSaveOutputT{}, projectErr(err)
		}
		var outVer *string
		if saved.Version != "" {
			v := saved.Version
			outVer = &v
		}
		return gen.ProjectSkillSaveOutputT{
			ScopeDir: in.ScopeDir,
			Meta: gen.ProjectSkillSaveOutputMeta{
				Name:        saved.Name,
				Description: saved.Description,
				Version:     outVer,
			},
		}, nil
	})
	contract.CallTyped(r, gen.ProcProjectSkillDelete, func(_ context.Context, _ contract.Caller, in gen.ProjectSkillDeleteInputT) (gen.ProjectSkillDeleteOutputT, error) {
		if err := s.DeleteSkill(in.ProjectId, in.ScopeDir, in.Name); err != nil {
			return gen.ProjectSkillDeleteOutputT{}, projectErr(err)
		}
		return gen.ProjectSkillDeleteOutputT{Ok: true}, nil
	})
}
