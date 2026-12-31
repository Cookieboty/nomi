package mobilecp

import (
	"context"
	"encoding/json"
	"path"
	"strings"
)

const (
	maxWorkspaceFileEntries = 300
	maxWorkspaceReadBytes   = 128 << 10
)

// WorkspaceFileEntry：工作区文件树 / 搜索结果单条（只暴露项目内相对路径）。
type WorkspaceFileEntry struct {
	RelPath string `json:"relPath"`
	Name    string `json:"name"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size,omitempty"`
	Ext     string `json:"ext,omitempty"`
}

// WorkspaceFilesReq：workspace.files 的请求参数。
type WorkspaceFilesReq struct {
	SessionID string `json:"sessionId,omitempty"`
	ProjectID string `json:"projectId,omitempty"`
	SubPath   string `json:"subPath,omitempty"`
	Query     string `json:"query,omitempty"`
}

// WorkspaceFilesResult：workspace.files 返回载荷。
type WorkspaceFilesResult struct {
	ProjectName string               `json:"projectName"`
	SubPath     string               `json:"subPath"`
	Truncated   bool                 `json:"truncated,omitempty"`
	Entries     []WorkspaceFileEntry `json:"entries"`
}

// WorkspaceReadFileReq：workspace.readFile 请求参数。
type WorkspaceReadFileReq struct {
	SessionID string `json:"sessionId,omitempty"`
	ProjectID string `json:"projectId,omitempty"`
	RelPath   string `json:"relPath"`
}

// WorkspaceFileContent：workspace.readFile 只读文件内容预览。
type WorkspaceFileContent struct {
	RelPath   string `json:"relPath"`
	Name      string `json:"name"`
	Language  string `json:"language,omitempty"`
	Size      int64  `json:"size"`
	IsBinary  bool   `json:"isBinary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Content   string `json:"content,omitempty"`
}

// WorkspaceFilesExtensions：授权项目文件浏览与只读源码预览接口。
type WorkspaceFilesExtensions interface {
	ListWorkspaceFiles(ctx context.Context, req WorkspaceFilesReq) (WorkspaceFilesResult, error)
	ReadWorkspaceFile(ctx context.Context, req WorkspaceReadFileReq) (WorkspaceFileContent, error)
}

// sanitizeRelPath 校验并规范化项目内相对路径（拒绝绝对路径、盘符、空字节与 .. 越界）。
func sanitizeRelPath(raw string) (string, error) {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if s == "" || s == "." || s == "/" {
		return "", nil
	}
	if strings.ContainsRune(s, 0) {
		return "", errCode(CodeBadInput, "invalid path")
	}
	if strings.HasPrefix(s, "/") || (len(s) >= 2 && s[1] == ':') {
		return "", errCode(CodeBadInput, "absolute paths are not allowed")
	}
	s = strings.TrimPrefix(s, "./")
	parts := strings.Split(s, "/")
	for _, p := range parts {
		if p == ".." {
			return "", errCode(CodeForbidden, "path traversal is not allowed")
		}
	}
	clean := path.Clean(s)
	if clean == "." {
		return "", nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", errCode(CodeForbidden, "path traversal is not allowed")
	}
	return clean, nil
}

func (s *Service) workspaceFilesExt() (WorkspaceFilesExtensions, error) {
	src, err := s.source()
	if err != nil {
		return nil, err
	}
	ext, ok := src.(WorkspaceFilesExtensions)
	if !ok {
		return nil, errCode(CodeUnavailable, "workspace file browsing is not available")
	}
	return ext, nil
}

func (s *Service) doWorkspaceFiles(ctx context.Context, raw json.RawMessage) (any, error) {
	var in WorkspaceFilesReq
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, errCode(CodeBadInput, "bad params")
		}
	}
	in.SessionID = strings.TrimSpace(in.SessionID)
	in.ProjectID = strings.TrimSpace(in.ProjectID)
	if in.SessionID != "" {
		if err := requireSessionID(in.SessionID); err != nil {
			return nil, err
		}
	}
	cleanSub, err := sanitizeRelPath(in.SubPath)
	if err != nil {
		return nil, err
	}
	in.SubPath = cleanSub
	in.Query = clipText(strings.TrimSpace(in.Query), 120)

	ext, err := s.workspaceFilesExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.ListWorkspaceFiles(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	if len(res.Entries) > maxWorkspaceFileEntries {
		res.Entries = res.Entries[:maxWorkspaceFileEntries]
		res.Truncated = true
	}
	if res.Entries == nil {
		res.Entries = []WorkspaceFileEntry{}
	}
	return res, nil
}

func (s *Service) doWorkspaceReadFile(ctx context.Context, raw json.RawMessage) (any, error) {
	var in WorkspaceReadFileReq
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	in.SessionID = strings.TrimSpace(in.SessionID)
	in.ProjectID = strings.TrimSpace(in.ProjectID)
	if in.SessionID != "" {
		if err := requireSessionID(in.SessionID); err != nil {
			return nil, err
		}
	}
	cleanRel, err := sanitizeRelPath(in.RelPath)
	if err != nil {
		return nil, err
	}
	if cleanRel == "" {
		return nil, errCode(CodeBadInput, "relPath is required")
	}
	in.RelPath = cleanRel

	ext, err := s.workspaceFilesExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.ReadWorkspaceFile(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	if len(res.Content) > maxWorkspaceReadBytes {
		res.Content = clipText(res.Content, maxWorkspaceReadBytes)
		res.Truncated = true
	}
	return res, nil
}
