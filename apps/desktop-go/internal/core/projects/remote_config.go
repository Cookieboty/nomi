package projects

import (
	"context"
	"path"
	"sort"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sshremote"
)

func (s *Store) remoteProjectRoot(projectID string) (Project, string, error) {
	p, ok := s.Get(projectID)
	if !ok {
		return Project{}, "", ErrNotFound
	}
	if s.d.Remote == nil {
		return Project{}, "", &FolderError{Dir: p.Primary, Reason: "SSH remote manager unavailable"}
	}
	parsed, err := sshremote.ParseURI(p.Primary)
	if err != nil {
		return Project{}, "", &FolderError{Dir: p.Primary, Reason: err.Error()}
	}
	return p, parsed.RemotePath, nil
}

func remoteSafeJoin(root, rel string) (string, error) {
	cleanRel := strings.TrimSpace(strings.ReplaceAll(rel, `\`, "/"))
	if cleanRel == "" || strings.HasPrefix(cleanRel, "/") || strings.Contains(cleanRel, "..") {
		return "", ErrPathEscape
	}
	joined := sshremote.CleanRemotePath(path.Join(root, cleanRel))
	if !sshremote.InsidePOSIX(joined, root) {
		return "", ErrPathEscape
	}
	return joined, nil
}

func (s *Store) listRulesRemote(projectID string) ([]RuleFile, error) {
	_, root, err := s.remoteProjectRoot(projectID)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	out := make([]RuleFile, 0, len(alwaysListedRuleFiles)+len(optionalRuleFiles))
	inspect := func(rel string, always bool) {
		target, rErr := remoteSafeJoin(root, rel)
		if rErr != nil {
			if always {
				out = append(out, RuleFile{Path: rel, Exists: false})
			}
			return
		}
		st, sErr := s.d.Remote.Stat(ctx, projectID, target)
		if sErr != nil || !st.Exists || st.IsDir {
			if always {
				out = append(out, RuleFile{Path: rel, Exists: false})
			}
			return
		}
		out = append(out, RuleFile{
			Path:      rel,
			Exists:    true,
			Size:      st.Size,
			UpdatedAt: int64(st.MtimeMs),
		})
	}
	for _, rel := range alwaysListedRuleFiles {
		inspect(rel, true)
	}
	for _, rel := range optionalRuleFiles {
		inspect(rel, false)
	}
	return out, nil
}

func (s *Store) readRuleRemote(projectID, rel string) (RuleContent, error) {
	_, root, err := s.remoteProjectRoot(projectID)
	if err != nil {
		return RuleContent{}, err
	}
	target, err := remoteSafeJoin(root, rel)
	if err != nil {
		return RuleContent{}, err
	}
	ctx := context.Background()
	st, err := s.d.Remote.Stat(ctx, projectID, target)
	if err != nil {
		return RuleContent{}, err
	}
	if !st.Exists {
		return RuleContent{Path: rel, Exists: false, Content: ""}, nil
	}
	if st.IsDir {
		return RuleContent{}, ErrInvalidRulePath
	}
	if st.Size > maxConfigBytes {
		return RuleContent{}, ErrConfigTooLarge
	}
	raw, _, err := s.d.Remote.ReadFile(ctx, projectID, target, maxConfigBytes)
	if err != nil {
		return RuleContent{}, err
	}
	return RuleContent{Path: rel, Exists: true, Content: string(raw)}, nil
}

func (s *Store) writeRuleRemote(projectID, rel, content string) error {
	_, root, err := s.remoteProjectRoot(projectID)
	if err != nil {
		return err
	}
	target, err := remoteSafeJoin(root, rel)
	if err != nil {
		return err
	}
	return s.d.Remote.WriteFileAtomic(context.Background(), projectID, target, []byte(content), 0o644, true, false)
}

func (s *Store) deleteRuleRemote(projectID, rel string) error {
	_, root, err := s.remoteProjectRoot(projectID)
	if err != nil {
		return err
	}
	target, err := remoteSafeJoin(root, rel)
	if err != nil {
		return err
	}
	return s.d.Remote.Remove(context.Background(), projectID, target, false)
}

func (s *Store) listSkillFilesRemote(ctx context.Context, projectID, skillDir string) []string {
	entries, err := s.d.Remote.ReadDir(ctx, projectID, skillDir)
	if err != nil {
		return []string{}
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if strings.HasPrefix(e.Name, ".") {
			continue
		}
		out = append(out, e.Name)
	}
	sort.Strings(out)
	return out
}

func (s *Store) listSkillsRemote(projectID string) ([]SkillInfo, error) {
	_, root, err := s.remoteProjectRoot(projectID)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	out := []SkillInfo{}
	for _, scopeDir := range skillScopeOrder {
		scopePath, err := remoteSafeJoin(root, scopeDir)
		if err != nil {
			continue
		}
		entries, err := s.d.Remote.ReadDir(ctx, projectID, scopePath)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir || !skillNameRe.MatchString(entry.Name) {
				continue
			}
			skillDir := path.Join(scopePath, entry.Name)
			mdPath := path.Join(skillDir, "SKILL.md")
			raw, st, err := s.d.Remote.ReadFile(ctx, projectID, mdPath, maxConfigBytes)
			if err != nil || st.IsDir {
				continue
			}
			meta, _, err := parseProjectSkillMd(string(raw), entry.Name)
			if err != nil {
				continue
			}
			files := s.listSkillFilesRemote(ctx, projectID, skillDir)
			out = append(out, SkillInfo{
				ScopeDir:    scopeDir,
				Name:        entry.Name,
				Description: meta.Description,
				Version:     meta.Version,
				Path:        path.Join(scopeDir, entry.Name, "SKILL.md"),
				FileCount:   len(files),
			})
		}
	}
	return out, nil
}

func (s *Store) readSkillRemote(projectID, scopeDir, name string) (SkillDoc, error) {
	_, root, err := s.remoteProjectRoot(projectID)
	if err != nil {
		return SkillDoc{}, err
	}
	skillDir, err := remoteSafeJoin(root, path.Join(scopeDir, name))
	if err != nil {
		return SkillDoc{}, err
	}
	ctx := context.Background()
	raw, st, err := s.d.Remote.ReadFile(ctx, projectID, path.Join(skillDir, "SKILL.md"), maxConfigBytes)
	if err != nil {
		return SkillDoc{}, err
	}
	if st.IsDir {
		return SkillDoc{}, ErrPathEscape
	}
	meta, body, err := parseProjectSkillMd(string(raw), name)
	if err != nil {
		return SkillDoc{}, err
	}
	return SkillDoc{
		ScopeDir: scopeDir,
		Meta:     meta,
		Body:     body,
		Files:    s.listSkillFilesRemote(ctx, projectID, skillDir),
	}, nil
}

func (s *Store) saveSkillRemote(projectID, scopeDir string, meta SkillMeta, body, originalName string) (SkillMeta, error) {
	_, root, err := s.remoteProjectRoot(projectID)
	if err != nil {
		return SkillMeta{}, err
	}
	rendered := buildProjectSkillMd(meta, body)
	ctx := context.Background()
	newDir, err := remoteSafeJoin(root, path.Join(scopeDir, meta.Name))
	if err != nil {
		return SkillMeta{}, err
	}
	switch {
	case originalName == "":
		st, err := s.d.Remote.Stat(ctx, projectID, newDir)
		if err != nil {
			return SkillMeta{}, err
		}
		if st.Exists {
			return SkillMeta{}, ErrSkillExists
		}
		if err := s.d.Remote.WriteFileAtomic(ctx, projectID, path.Join(newDir, "SKILL.md"), []byte(rendered), 0o644, true, true); err != nil {
			return SkillMeta{}, err
		}
	case originalName != meta.Name:
		oldDir, err := remoteSafeJoin(root, path.Join(scopeDir, originalName))
		if err != nil {
			return SkillMeta{}, err
		}
		if err := s.d.Remote.Move(ctx, projectID, oldDir, newDir); err != nil {
			return SkillMeta{}, err
		}
		if err := s.d.Remote.WriteFileAtomic(ctx, projectID, path.Join(newDir, "SKILL.md"), []byte(rendered), 0o644, true, false); err != nil {
			_ = s.d.Remote.Move(ctx, projectID, newDir, oldDir)
			return SkillMeta{}, err
		}
	default:
		if err := s.d.Remote.WriteFileAtomic(ctx, projectID, path.Join(newDir, "SKILL.md"), []byte(rendered), 0o644, true, false); err != nil {
			return SkillMeta{}, err
		}
	}
	return SkillMeta{
		Name:        meta.Name,
		Description: strings.TrimSpace(meta.Description),
		Version:     strings.TrimSpace(meta.Version),
	}, nil
}

func (s *Store) deleteSkillRemote(projectID, scopeDir, name string) error {
	_, root, err := s.remoteProjectRoot(projectID)
	if err != nil {
		return err
	}
	skillDir, err := remoteSafeJoin(root, path.Join(scopeDir, name))
	if err != nil {
		return err
	}
	return s.d.Remote.Remove(context.Background(), projectID, skillDir, true)
}
