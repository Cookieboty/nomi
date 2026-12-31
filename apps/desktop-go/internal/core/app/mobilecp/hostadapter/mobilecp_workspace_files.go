package hostadapter

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

var workspaceSkipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"target":       true,
	".dart_tool":   true,
	"vendor":       true,
	".next":        true,
	".turbo":       true,
	"__pycache__":  true,
}

func (m *mobilecpSessionSource) resolveAuthorizedRoot(sessionID, projectID string) (string, string, error) {
	if m.projects == nil {
		return "", "", mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端项目存储未就绪")
	}
	pid := strings.TrimSpace(projectID)
	var fallbackCwd string
	if pid == "" && sessionID != "" {
		switch {
		case strings.HasPrefix(sessionID, mobilecpConvPrefix):
			if meta, _, ok := m.convMeta(sessionID[len(mobilecpConvPrefix):]); ok {
				pid = strings.TrimSpace(meta.ProjectID)
				fallbackCwd = strings.TrimSpace(meta.Cwd)
			}
		case strings.HasPrefix(sessionID, mobilecpTabPrefix):
			tid := sessionID[len(mobilecpTabPrefix):]
			if orch := m.orchestrator(); orch != nil && mobilecpTabIDOK(tid) {
				_ = callOrchSafe(func() {
					obj := orch.ListTabs()
					if obj == nil {
						return
					}
					items, _ := obj.Get("tabs").([]any)
					for _, x := range items {
						tab, _ := x.(*util.Obj)
						if tab != nil && util.Str(tab.Get("id")) == tid {
							pid = strings.TrimSpace(util.Str(tab.Get("projectId")))
							fallbackCwd = strings.TrimSpace(util.Str(tab.Get("cwd")))
							return
						}
					}
				})
			}
		}
	}
	if pid == "" && fallbackCwd != "" {
		if p, ok := m.projects.FindContaining(fallbackCwd); ok {
			pid = p.ID
		}
	}
	if pid == "" {
		return "", "", mobilecp.NewError(mobilecp.CodeForbidden, "请先为该会话绑定已授权项目目录")
	}
	proj, ok := m.projects.Get(pid)
	if !ok || strings.TrimSpace(proj.Primary) == "" {
		return "", "", mobilecp.NewError(mobilecp.CodeForbidden, "项目未授权或路径不可用")
	}
	root := filepath.Clean(proj.Primary)
	if m.checkProtectedDir != nil {
		if reason := m.checkProtectedDir(root); reason != "" {
			return "", "", mobilecp.NewError(mobilecp.CodeForbidden, reason)
		}
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", mobilecp.NewError(mobilecp.CodeNotFound, "项目目录不存在")
	}
	name := strings.TrimSpace(proj.Name)
	if name == "" {
		name = filepath.Base(root)
	}
	return realRoot, name, nil
}

func resolveWithinRoot(realRoot, relPath string) (string, error) {
	if relPath == "" {
		return realRoot, nil
	}
	candidate := filepath.Join(realRoot, filepath.FromSlash(relPath))
	realTarget, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if os.IsNotExist(err) {
			return "", mobilecp.NewError(mobilecp.CodeNotFound, "file or directory not found")
		}
		return "", mobilecp.NewError(mobilecp.CodeForbidden, "path is inaccessible")
	}
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", mobilecp.NewError(mobilecp.CodeForbidden, "path escapes project root")
	}
	return realTarget, nil
}

func detectCodeLanguage(name string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	switch ext {
	case "ts", "tsx", "mts", "cts":
		return "typescript"
	case "js", "jsx", "mjs", "cjs":
		return "javascript"
	case "go":
		return "go"
	case "dart":
		return "dart"
	case "py":
		return "python"
	case "rs":
		return "rust"
	case "kt", "kts":
		return "kotlin"
	case "swift":
		return "swift"
	case "ets":
		return "typescript"
	case "java":
		return "java"
	case "c", "h":
		return "c"
	case "cpp", "hpp", "cc":
		return "cpp"
	case "json", "json5":
		return "json"
	case "yaml", "yml":
		return "yaml"
	case "md", "markdown":
		return "markdown"
	case "sh", "bash", "zsh":
		return "bash"
	case "css", "scss":
		return "css"
	case "html", "htm", "xml", "plist", "svg":
		return "xml"
	case "sql":
		return "sql"
	case "toml":
		return "ini"
	default:
		return ext
	}
}

func (m *mobilecpSessionSource) ListWorkspaceFiles(ctx context.Context, req mobilecp.WorkspaceFilesReq) (mobilecp.WorkspaceFilesResult, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.WorkspaceFilesResult{}, err
	}
	realRoot, projName, err := m.resolveAuthorizedRoot(req.SessionID, req.ProjectID)
	if err != nil {
		return mobilecp.WorkspaceFilesResult{}, err
	}
	query := strings.ToLower(strings.TrimSpace(req.Query))
	res := mobilecp.WorkspaceFilesResult{
		ProjectName: projName,
		SubPath:     req.SubPath,
		Entries:     []mobilecp.WorkspaceFileEntry{},
	}

	if query == "" {
		dirPath, err := resolveWithinRoot(realRoot, req.SubPath)
		if err != nil {
			return res, err
		}
		items, err := os.ReadDir(dirPath)
		if err != nil {
			return res, mobilecp.NewError(mobilecp.CodeNotFound, "directory not readable")
		}
		for _, it := range items {
			name := it.Name()
			if name == ".git" || name == ".DS_Store" {
				continue
			}
			rel := name
			if req.SubPath != "" {
				rel = req.SubPath + "/" + name
			}
			var size int64
			isDir := it.IsDir()
			if !isDir {
				if info, ierr := it.Info(); ierr == nil {
					size = info.Size()
				}
			}
			res.Entries = append(res.Entries, mobilecp.WorkspaceFileEntry{
				RelPath: rel,
				Name:    name,
				IsDir:   isDir,
				Size:    size,
				Ext:     strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), "."),
			})
		}
		sort.Slice(res.Entries, func(i, j int) bool {
			if res.Entries[i].IsDir != res.Entries[j].IsDir {
				return res.Entries[i].IsDir
			}
			return strings.ToLower(res.Entries[i].Name) < strings.ToLower(res.Entries[j].Name)
		})
		if len(res.Entries) > 300 {
			res.Entries = res.Entries[:300]
			res.Truncated = true
		}
		return res, nil
	}

	// 关键词有界搜索（最多扫描 5000 个节点、返回前 80 条）
	const maxScan = 5000
	const maxHits = 80
	scanned := 0
	stopWalk := filepath.SkipAll
	_ = filepath.WalkDir(realRoot, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || ctx.Err() != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != realRoot && workspaceSkipDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}
		scanned++
		if scanned > maxScan || len(res.Entries) >= maxHits {
			res.Truncated = true
			return stopWalk
		}
		rel, rerr := filepath.Rel(realRoot, p)
		if rerr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if !strings.Contains(strings.ToLower(relSlash), query) {
			return nil
		}
		var size int64
		if info, ierr := d.Info(); ierr == nil {
			size = info.Size()
		}
		res.Entries = append(res.Entries, mobilecp.WorkspaceFileEntry{
			RelPath: relSlash,
			Name:    name,
			IsDir:   false,
			Size:    size,
			Ext:     strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), "."),
		})
		return nil
	})
	sort.Slice(res.Entries, func(i, j int) bool {
		return len(res.Entries[i].RelPath) < len(res.Entries[j].RelPath)
	})
	return res, nil
}

func (m *mobilecpSessionSource) ReadWorkspaceFile(ctx context.Context, req mobilecp.WorkspaceReadFileReq) (mobilecp.WorkspaceFileContent, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.WorkspaceFileContent{}, err
	}
	realRoot, _, err := m.resolveAuthorizedRoot(req.SessionID, req.ProjectID)
	if err != nil {
		return mobilecp.WorkspaceFileContent{}, err
	}
	target, err := resolveWithinRoot(realRoot, req.RelPath)
	if err != nil {
		return mobilecp.WorkspaceFileContent{}, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return mobilecp.WorkspaceFileContent{}, mobilecp.NewError(mobilecp.CodeNotFound, "file not found")
	}
	if info.IsDir() {
		return mobilecp.WorkspaceFileContent{}, mobilecp.NewError(mobilecp.CodeBadInput, "cannot read a directory")
	}
	f, err := os.Open(target)
	if err != nil {
		return mobilecp.WorkspaceFileContent{}, mobilecp.NewError(mobilecp.CodeForbidden, "file not readable")
	}
	defer f.Close()

	const maxBytes = 128 << 10
	buf, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return mobilecp.WorkspaceFileContent{}, err
	}
	truncated := false
	if len(buf) > maxBytes {
		buf = buf[:maxBytes]
		truncated = true
	}
	probe := buf
	if len(probe) > 8192 {
		probe = probe[:8192]
	}
	out := mobilecp.WorkspaceFileContent{
		RelPath:  req.RelPath,
		Name:     filepath.Base(req.RelPath),
		Language: detectCodeLanguage(req.RelPath),
		Size:     info.Size(),
	}
	if bytes.IndexByte(probe, 0) >= 0 {
		out.IsBinary = true
		return out, nil
	}
	for len(buf) > 0 && !utf8.Valid(buf) && truncated {
		buf = buf[:len(buf)-1]
	}
	out.Content = string(buf)
	out.Truncated = truncated
	return out, nil
}
