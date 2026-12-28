package projects

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const maxConfigBytes = 512 * 1024

var (
	// 标准项目规范文件：前三个始终展示（存在或未创建），后两个存在时一并展示且支持读写删。
	alwaysListedRuleFiles = []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md"}
	optionalRuleFiles     = []string{".cursorrules", ".github/copilot-instructions.md"}
	allowedRuleFiles      = map[string]bool{
		"AGENTS.md":                       true,
		"CLAUDE.md":                       true,
		"GEMINI.md":                       true,
		".cursorrules":                    true,
		".github/copilot-instructions.md": true,
	}
	allowedSkillScopeDirs = map[string]bool{
		".agents/skills": true,
		".claude/skills": true,
		".grok/skills":   true,
	}
	skillScopeOrder = []string{".agents/skills", ".claude/skills", ".grok/skills"}

	skillNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	skillFmRe   = regexp.MustCompile(`^---\r?\n([\s\S]*?)\r?\n---\r?\n?([\s\S]*)$`)
	skillKvRe   = regexp.MustCompile(`^([A-Za-z_][\w-]*)\s*:\s*(.*)$`)
	skillWsRe   = regexp.MustCompile(`\s+`)
	needQuoteRe = regexp.MustCompile(`[:#'"\n]`)
)

// RuleFile：项目规范文件概览
type RuleFile struct {
	Path      string `json:"path"`
	Exists    bool   `json:"exists"`
	Size      int64  `json:"size"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
}

// RuleContent：项目规范文件正文
type RuleContent struct {
	Path    string `json:"path"`
	Exists  bool   `json:"exists"`
	Content string `json:"content"`
}

// SkillMeta：项目级 Skill 元信息（与 extensions.SkillMeta 兼容，避免跨包循环依赖）
type SkillMeta struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version,omitempty"`
}

// SkillInfo：项目级 Skill 列表项
type SkillInfo struct {
	ScopeDir    string `json:"scopeDir"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version,omitempty"`
	Path        string `json:"path"`
	FileCount   int    `json:"fileCount"`
}

// SkillDoc：项目级 Skill 完整内容
type SkillDoc struct {
	ScopeDir string    `json:"scopeDir"`
	Meta     SkillMeta `json:"meta"`
	Body     string    `json:"body"`
	Files    []string  `json:"files"`
}

var (
	ErrInvalidRulePath  = errors.New("unsupported project rule file path")
	ErrInvalidSkillDir  = errors.New("unsupported project skill directory")
	ErrInvalidSkillName = errors.New("skill name must be 1-64 lowercase alphanumeric or hyphen chars")
	ErrSkillExists      = errors.New("skill already exists")
	ErrConfigTooLarge   = errors.New("config file exceeds 512KB limit")
	ErrPathEscape       = errors.New("path escapes project root")
)

func (s *Store) resolvePrimaryRoot(projectID string) (string, error) {
	p, ok := s.Get(projectID)
	if !ok {
		return "", ErrNotFound
	}
	roots := s.Roots(projectID)
	if roots.Empty() {
		return "", &FolderError{Dir: p.Primary, Reason: "missing"}
	}
	real, err := filepath.EvalSymlinks(roots.Primary)
	if err != nil {
		return "", &FolderError{Dir: roots.Primary, Reason: "missing"}
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return "", &FolderError{Dir: roots.Primary, Reason: "missing"}
	}
	return real, nil
}

func (s *Store) withinPrimary(primaryReal, candidate string) bool {
	if s.d.Inside != nil {
		return s.d.Inside(candidate, primaryReal)
	}
	rel, err := filepath.Rel(primaryReal, candidate)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// resolveSafeTarget 解析位于 primaryReal 下的目标路径（允许末级尚不存在，但所有已存在的祖先目录不能通过软链逃逸）。
func (s *Store) resolveSafeTarget(primaryReal, rel string) (string, error) {
	cleanRel := filepath.FromSlash(strings.TrimSpace(rel))
	if cleanRel == "" || filepath.IsAbs(cleanRel) {
		return "", ErrPathEscape
	}
	joined := filepath.Join(primaryReal, cleanRel)
	if !s.withinPrimary(primaryReal, joined) {
		return "", ErrPathEscape
	}
	// 自底向上找到第一个已存在的节点并做 EvalSymlinks，确保任何中间软链都不跳出项目根目录。
	probe := joined
	var tail []string
	for {
		info, err := os.Lstat(probe)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 && len(tail) == 0 {
				// 目标本身是软链：解析真实目标后再验一次，逃逸则拒绝。
				realTarget, rErr := filepath.EvalSymlinks(probe)
				if rErr != nil || !s.withinPrimary(primaryReal, realTarget) {
					return "", ErrPathEscape
				}
			}
			realBase, rErr := filepath.EvalSymlinks(probe)
			if rErr != nil || !s.withinPrimary(primaryReal, realBase) {
				return "", ErrPathEscape
			}
			for i := len(tail) - 1; i >= 0; i-- {
				realBase = filepath.Join(realBase, tail[i])
			}
			if !s.withinPrimary(primaryReal, realBase) {
				return "", ErrPathEscape
			}
			return realBase, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", ErrPathEscape
		}
		tail = append(tail, filepath.Base(probe))
		probe = parent
	}
}

func isPlainDir(info os.FileInfo) bool {
	return info.Mode()&os.ModeType == os.ModeDir
}

func isPlainFile(info os.FileInfo) bool {
	return info.Mode().IsRegular()
}

// resolveSafeEntry 安全解析父目录后拼回原始末级入口，不跟随末级自身的软链或挂载点。
func (s *Store) resolveSafeEntry(primaryReal, rel string) (string, error) {
	cleanRel := filepath.FromSlash(strings.TrimSpace(rel))
	if cleanRel == "" || filepath.IsAbs(cleanRel) {
		return "", ErrPathEscape
	}
	joined := filepath.Join(primaryReal, cleanRel)
	if !s.withinPrimary(primaryReal, joined) {
		return "", ErrPathEscape
	}
	base := filepath.Base(cleanRel)
	if base == "" || base == "." || base == ".." {
		return "", ErrPathEscape
	}
	parent := filepath.Dir(cleanRel)
	realParent := primaryReal
	if parent != "." {
		var err error
		realParent, err = s.resolveSafeTarget(primaryReal, filepath.ToSlash(parent))
		if err != nil {
			return "", err
		}
	}
	entry := filepath.Join(realParent, base)
	if !s.withinPrimary(primaryReal, entry) {
		return "", ErrPathEscape
	}
	return entry, nil
}

func writeFileExclusive(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".nomi-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ListRules 列出项目主目录的规范文件状态。
func (s *Store) ListRules(projectID string) ([]RuleFile, error) {
	if p, ok := s.Get(projectID); ok && p.IsSSH() {
		return s.listRulesRemote(projectID)
	}
	primaryReal, err := s.resolvePrimaryRoot(projectID)
	if err != nil {
		return nil, err
	}
	out := make([]RuleFile, 0, len(alwaysListedRuleFiles)+len(optionalRuleFiles))
	inspect := func(rel string, always bool) {
		target, rErr := s.resolveSafeTarget(primaryReal, rel)
		if rErr != nil {
			if always {
				out = append(out, RuleFile{Path: rel, Exists: false, Size: 0})
			}
			return
		}
		info, sErr := os.Stat(target)
		if sErr != nil || !info.Mode().IsRegular() {
			if always {
				out = append(out, RuleFile{Path: rel, Exists: false, Size: 0})
			}
			return
		}
		out = append(out, RuleFile{
			Path:      rel,
			Exists:    true,
			Size:      info.Size(),
			UpdatedAt: info.ModTime().UnixMilli(),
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

// ReadRule 读取允许的项目规范文件；不存在时返回 Exists=false 与空正文。
func (s *Store) ReadRule(projectID, rel string) (RuleContent, error) {
	rel = strings.TrimSpace(rel)
	if !allowedRuleFiles[rel] {
		return RuleContent{}, ErrInvalidRulePath
	}
	if p, ok := s.Get(projectID); ok && p.IsSSH() {
		return s.readRuleRemote(projectID, rel)
	}
	primaryReal, err := s.resolvePrimaryRoot(projectID)
	if err != nil {
		return RuleContent{}, err
	}
	target, err := s.resolveSafeTarget(primaryReal, rel)
	if err != nil {
		return RuleContent{}, err
	}
	info, err := os.Stat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return RuleContent{Path: rel, Exists: false, Content: ""}, nil
		}
		return RuleContent{}, err
	}
	if !info.Mode().IsRegular() {
		return RuleContent{}, ErrInvalidRulePath
	}
	if info.Size() > maxConfigBytes {
		return RuleContent{}, ErrConfigTooLarge
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		return RuleContent{}, err
	}
	return RuleContent{Path: rel, Exists: true, Content: string(raw)}, nil
}

// WriteRule 写入（或新建）项目规范文件。
func (s *Store) WriteRule(projectID, rel, content string) error {
	rel = strings.TrimSpace(rel)
	if !allowedRuleFiles[rel] {
		return ErrInvalidRulePath
	}
	if len(content) > maxConfigBytes {
		return ErrConfigTooLarge
	}
	if p, ok := s.Get(projectID); ok && p.IsSSH() {
		return s.writeRuleRemote(projectID, rel, content)
	}
	primaryReal, err := s.resolvePrimaryRoot(projectID)
	if err != nil {
		return err
	}
	target, err := s.resolveSafeEntry(primaryReal, rel)
	if err != nil {
		return err
	}
	if info, err := os.Lstat(target); err == nil {
		if !isPlainFile(info) {
			return ErrPathEscape
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return writeFileAtomic(target, []byte(content))
}

// DeleteRule 删除项目规范文件（幂等：不存在也返回 nil）。
func (s *Store) DeleteRule(projectID, rel string) error {
	rel = strings.TrimSpace(rel)
	if !allowedRuleFiles[rel] {
		return ErrInvalidRulePath
	}
	if p, ok := s.Get(projectID); ok && p.IsSSH() {
		return s.deleteRuleRemote(projectID, rel)
	}
	primaryReal, err := s.resolvePrimaryRoot(projectID)
	if err != nil {
		return err
	}
	target, err := s.resolveSafeEntry(primaryReal, rel)
	if err != nil {
		return err
	}
	info, err := os.Lstat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !isPlainFile(info) {
		return ErrPathEscape
	}
	return os.Remove(target)
}

func parseProjectSkillMd(text string, fallbackName string) (SkillMeta, string, error) {
	src := strings.TrimPrefix(text, "\uFEFF")
	m := skillFmRe.FindStringSubmatch(src)
	if m == nil {
		if !skillNameRe.MatchString(fallbackName) {
			return SkillMeta{}, "", ErrInvalidSkillName
		}
		body := strings.TrimSpace(src)
		return SkillMeta{Name: fallbackName, Description: ""}, body, nil
	}
	vals := map[string]string{}
	for _, line := range strings.Split(m[1], "\n") {
		line = strings.TrimSuffix(line, "\r")
		kv := skillKvRe.FindStringSubmatch(strings.TrimSpace(line))
		if kv == nil {
			continue
		}
		v := strings.TrimSpace(kv[2])
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		vals[strings.ToLower(kv[1])] = v
	}
	name := strings.TrimSpace(vals["name"])
	if name == "" {
		name = fallbackName
	}
	if !skillNameRe.MatchString(name) {
		return SkillMeta{}, "", ErrInvalidSkillName
	}
	desc := strings.TrimSpace(skillWsRe.ReplaceAllString(vals["description"], " "))
	if len(desc) > 1024 {
		desc = desc[:1024]
	}
	return SkillMeta{
		Name:        name,
		Description: desc,
		Version:     strings.TrimSpace(vals["version"]),
	}, strings.TrimSpace(m[2]), nil
}

func buildProjectSkillMd(meta SkillMeta, body string) string {
	quote := func(s string) string {
		if needQuoteRe.MatchString(s) {
			b, _ := json.Marshal(s)
			return string(b)
		}
		return s
	}
	desc := strings.ReplaceAll(strings.TrimSpace(meta.Description), "\n", " ")
	lines := []string{
		"name: " + meta.Name,
		"description: " + quote(desc),
	}
	if ver := strings.TrimSpace(meta.Version); ver != "" {
		lines = append(lines, "version: "+quote(ver))
	}
	trimmedBody := strings.TrimSpace(body)
	if trimmedBody == "" {
		return "---\n" + strings.Join(lines, "\n") + "\n---\n"
	}
	return "---\n" + strings.Join(lines, "\n") + "\n---\n\n" + trimmedBody + "\n"
}

func listSkillFiles(skillDir string) []string {
	entries, err := os.ReadDir(skillDir)
	if err != nil {
		return []string{}
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// ListSkills 列出项目目录下的所有项目级 Skill（.agents/skills、.claude/skills、.grok/skills）。
func (s *Store) ListSkills(projectID string) ([]SkillInfo, error) {
	if p, ok := s.Get(projectID); ok && p.IsSSH() {
		return s.listSkillsRemote(projectID)
	}
	primaryReal, err := s.resolvePrimaryRoot(projectID)
	if err != nil {
		return nil, err
	}
	out := []SkillInfo{}
	for _, scopeDir := range skillScopeOrder {
		scopePath, rErr := s.resolveSafeTarget(primaryReal, scopeDir)
		if rErr != nil {
			continue
		}
		entries, err := os.ReadDir(scopePath)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if !skillNameRe.MatchString(name) {
				continue
			}
			skillDir := filepath.Join(scopePath, name)
			realSkillDir, err := filepath.EvalSymlinks(skillDir)
			if err != nil || !s.withinPrimary(primaryReal, realSkillDir) {
				continue
			}
			dirInfo, err := os.Stat(realSkillDir)
			if err != nil || !dirInfo.IsDir() {
				continue
			}
			mdPath := filepath.Join(realSkillDir, "SKILL.md")
			realMd, err := filepath.EvalSymlinks(mdPath)
			if err != nil || !s.withinPrimary(primaryReal, realMd) {
				continue
			}
			mdInfo, err := os.Stat(realMd)
			if err != nil || !mdInfo.Mode().IsRegular() || mdInfo.Size() > maxConfigBytes {
				continue
			}
			raw, err := os.ReadFile(realMd)
			if err != nil {
				continue
			}
			meta, _, err := parseProjectSkillMd(string(raw), name)
			if err != nil {
				continue
			}
			files := listSkillFiles(realSkillDir)
			out = append(out, SkillInfo{
				ScopeDir:    scopeDir,
				Name:        name,
				Description: meta.Description,
				Version:     meta.Version,
				Path:        filepath.ToSlash(filepath.Join(scopeDir, name, "SKILL.md")),
				FileCount:   len(files),
			})
		}
	}
	return out, nil
}

// ReadSkill 读取指定作用域目录下的项目 Skill 文档。
func (s *Store) ReadSkill(projectID, scopeDir, name string) (SkillDoc, error) {
	if !allowedSkillScopeDirs[scopeDir] {
		return SkillDoc{}, ErrInvalidSkillDir
	}
	if !skillNameRe.MatchString(name) {
		return SkillDoc{}, ErrInvalidSkillName
	}
	if p, ok := s.Get(projectID); ok && p.IsSSH() {
		return s.readSkillRemote(projectID, scopeDir, name)
	}
	primaryReal, err := s.resolvePrimaryRoot(projectID)
	if err != nil {
		return SkillDoc{}, err
	}
	mdRel := filepath.ToSlash(filepath.Join(scopeDir, name, "SKILL.md"))
	mdTarget, err := s.resolveSafeTarget(primaryReal, mdRel)
	if err != nil {
		return SkillDoc{}, err
	}
	info, err := os.Stat(mdTarget)
	if err != nil {
		return SkillDoc{}, err
	}
	if !info.Mode().IsRegular() {
		return SkillDoc{}, ErrPathEscape
	}
	if info.Size() > maxConfigBytes {
		return SkillDoc{}, ErrConfigTooLarge
	}
	raw, err := os.ReadFile(mdTarget)
	if err != nil {
		return SkillDoc{}, err
	}
	meta, body, err := parseProjectSkillMd(string(raw), name)
	if err != nil {
		return SkillDoc{}, err
	}
	return SkillDoc{
		ScopeDir: scopeDir,
		Meta:     meta,
		Body:     body,
		Files:    listSkillFiles(filepath.Dir(mdTarget)),
	}, nil
}

// SaveSkill 保存或新建项目 Skill（新建采用排他创建防止静默覆盖；改名前先完成全部校验并在写入失败时回滚）。
func (s *Store) SaveSkill(projectID, scopeDir string, meta SkillMeta, body, originalName string) (SkillMeta, error) {
	if !allowedSkillScopeDirs[scopeDir] {
		return SkillMeta{}, ErrInvalidSkillDir
	}
	meta.Name = strings.TrimSpace(meta.Name)
	if !skillNameRe.MatchString(meta.Name) {
		return SkillMeta{}, ErrInvalidSkillName
	}
	originalName = strings.TrimSpace(originalName)
	if originalName != "" && !skillNameRe.MatchString(originalName) {
		return SkillMeta{}, ErrInvalidSkillName
	}
	if len(body) > maxConfigBytes {
		return SkillMeta{}, ErrConfigTooLarge
	}
	rendered := buildProjectSkillMd(meta, body)
	if len(rendered) > maxConfigBytes {
		return SkillMeta{}, ErrConfigTooLarge
	}
	if p, ok := s.Get(projectID); ok && p.IsSSH() {
		return s.saveSkillRemote(projectID, scopeDir, meta, body, originalName)
	}
	primaryReal, err := s.resolvePrimaryRoot(projectID)
	if err != nil {
		return SkillMeta{}, err
	}
	scopePath, err := s.resolveSafeTarget(primaryReal, scopeDir)
	if err != nil {
		return SkillMeta{}, err
	}
	if scopeInfo, sErr := os.Stat(scopePath); sErr == nil && !scopeInfo.IsDir() {
		return SkillMeta{}, ErrPathEscape
	}

	switch {
	case originalName == "":
		targetDir, err := s.resolveSafeEntry(primaryReal, filepath.ToSlash(filepath.Join(scopeDir, meta.Name)))
		if err != nil {
			return SkillMeta{}, err
		}
		if err := os.MkdirAll(filepath.Dir(targetDir), 0o755); err != nil {
			return SkillMeta{}, err
		}
		if err := os.Mkdir(targetDir, 0o755); err != nil {
			if os.IsExist(err) {
				return SkillMeta{}, fmt.Errorf("%w: %q", ErrSkillExists, meta.Name)
			}
			return SkillMeta{}, err
		}
		mdTarget := filepath.Join(targetDir, "SKILL.md")
		if err := writeFileExclusive(mdTarget, []byte(rendered)); err != nil {
			_ = os.Remove(mdTarget)
			_ = os.Remove(targetDir)
			return SkillMeta{}, err
		}
	case originalName != meta.Name:
		oldDir, err := s.resolveSafeEntry(primaryReal, filepath.ToSlash(filepath.Join(scopeDir, originalName)))
		if err != nil {
			return SkillMeta{}, err
		}
		newDir, err := s.resolveSafeEntry(primaryReal, filepath.ToSlash(filepath.Join(scopeDir, meta.Name)))
		if err != nil {
			return SkillMeta{}, err
		}
		oldInfo, err := os.Lstat(oldDir)
		if err != nil {
			return SkillMeta{}, err
		}
		if !isPlainDir(oldInfo) {
			return SkillMeta{}, ErrPathEscape
		}
		oldMd := filepath.Join(oldDir, "SKILL.md")
		if mdInfo, err := os.Lstat(oldMd); err == nil {
			if !isPlainFile(mdInfo) {
				return SkillMeta{}, ErrPathEscape
			}
		} else if !os.IsNotExist(err) {
			return SkillMeta{}, err
		}
		if _, err := os.Lstat(newDir); err == nil {
			return SkillMeta{}, fmt.Errorf("%w: %q", ErrSkillExists, meta.Name)
		} else if !os.IsNotExist(err) {
			return SkillMeta{}, err
		}
		if err := os.MkdirAll(filepath.Dir(newDir), 0o755); err != nil {
			return SkillMeta{}, err
		}
		if err := os.Rename(oldDir, newDir); err != nil {
			return SkillMeta{}, err
		}
		mdTarget := filepath.Join(newDir, "SKILL.md")
		if mdInfo, err := os.Lstat(mdTarget); err == nil {
			if !isPlainFile(mdInfo) {
				_ = os.Rename(newDir, oldDir)
				return SkillMeta{}, ErrPathEscape
			}
		} else if !os.IsNotExist(err) {
			_ = os.Rename(newDir, oldDir)
			return SkillMeta{}, err
		}
		if err := writeFileAtomic(mdTarget, []byte(rendered)); err != nil {
			_ = os.Rename(newDir, oldDir)
			return SkillMeta{}, err
		}
	default:
		targetDir, err := s.resolveSafeEntry(primaryReal, filepath.ToSlash(filepath.Join(scopeDir, meta.Name)))
		if err != nil {
			return SkillMeta{}, err
		}
		if dirInfo, err := os.Lstat(targetDir); err == nil {
			if !isPlainDir(dirInfo) {
				return SkillMeta{}, ErrPathEscape
			}
		} else if !os.IsNotExist(err) {
			return SkillMeta{}, err
		}
		mdTarget := filepath.Join(targetDir, "SKILL.md")
		if mdInfo, err := os.Lstat(mdTarget); err == nil {
			if !isPlainFile(mdInfo) {
				return SkillMeta{}, ErrPathEscape
			}
		} else if !os.IsNotExist(err) {
			return SkillMeta{}, err
		}
		if err := writeFileAtomic(mdTarget, []byte(rendered)); err != nil {
			return SkillMeta{}, err
		}
	}

	return SkillMeta{
		Name:        meta.Name,
		Description: strings.TrimSpace(meta.Description),
		Version:     strings.TrimSpace(meta.Version),
	}, nil
}

// DeleteSkill 删除项目级 Skill 目录（严格限制在 <primaryReal>/<scopeDir>/<validName>，绝不跟随软链或目录连接点）。
func (s *Store) DeleteSkill(projectID, scopeDir, name string) error {
	if !allowedSkillScopeDirs[scopeDir] {
		return ErrInvalidSkillDir
	}
	if !skillNameRe.MatchString(name) {
		return ErrInvalidSkillName
	}
	if p, ok := s.Get(projectID); ok && p.IsSSH() {
		return s.deleteSkillRemote(projectID, scopeDir, name)
	}
	primaryReal, err := s.resolvePrimaryRoot(projectID)
	if err != nil {
		return err
	}
	skillDir, err := s.resolveSafeEntry(primaryReal, filepath.ToSlash(filepath.Join(scopeDir, name)))
	if err != nil {
		return err
	}
	info, err := os.Lstat(skillDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !isPlainDir(info) {
		return ErrPathEscape
	}
	return os.RemoveAll(skillDir)
}
