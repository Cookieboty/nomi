package mobilecp

import (
	"context"
	"encoding/json"
	"path"
	"strings"
)

const (
	maxSendAttachments    = 4
	maxSendAttachmentByte = 64 << 10
	maxSendFileRefs       = 8
	maxSessionTitleRunes  = 120
)

// SendTextAttachment：sessions.send 携带的小型文本 / 代码 / Markdown 附件（严禁传二进制大文件）。
type SendTextAttachment struct {
	Name    string `json:"name"`
	Mime    string `json:"mime,omitempty"`
	Content string `json:"content"`
}

// SessionListOptionsExtensions：支持按需包含已归档会话。
type SessionListOptionsExtensions interface {
	ListWithOptions(ctx context.Context, includeArchived bool) ([]SessionSummary, error)
}

// SessionManageExtensions：会话生命周期管理、恢复提示处理与消息回滚/重新生成。
type SessionManageExtensions interface {
	RenameSession(ctx context.Context, sessionID, title string) (SessionSummary, error)
	PinSession(ctx context.Context, sessionID string, pinned bool) (SessionSummary, error)
	ArchiveSession(ctx context.Context, sessionID string, archived bool) (SessionSummary, error)
	DeleteSession(ctx context.Context, sessionID string) error
	ResolveRecovery(ctx context.Context, sessionID, decision string) (SessionSummary, error)
	RewindSession(ctx context.Context, req RewindSessionReq) (RewindSessionResult, error)
}

// RichSendExtensions：带 @file 引用和文本附件的发送接口。
type RichSendExtensions interface {
	SendRich(ctx context.Context, req RichSendReq) error
}

// RichSendReq：sessions.send 的扩展发送载荷。
type RichSendReq struct {
	SessionID   string
	Text        string
	Images      []SendImagePayload
	FileRefs    []string
	Attachments []SendTextAttachment
}

// RewindSessionReq：sessions.rewind 的请求参数。
type RewindSessionReq struct {
	SessionID  string `json:"sessionId"`
	MessageID  string `json:"messageId,omitempty"`
	EditText   string `json:"editText,omitempty"`
	Regenerate bool   `json:"regenerate,omitempty"`
}

// RewindSessionResult：sessions.rewind 的返回值。
type RewindSessionResult struct {
	SessionID       string `json:"sessionId"`
	RewoundToID     string `json:"rewoundToId"`
	Resent          bool   `json:"resent"`
	ResentText      string `json:"resentText,omitempty"`
}

func parseSendAttachments(raw []SendTextAttachment) ([]SendTextAttachment, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > maxSendAttachments {
		return nil, errCode(CodeBadInput, "too many text attachments")
	}
	out := make([]SendTextAttachment, 0, len(raw))
	for _, a := range raw {
		base := path.Base(strings.ReplaceAll(strings.TrimSpace(a.Name), "\\", "/"))
		name, err := CleanFileName(base)
		if err != nil || name == "" {
			return nil, errCode(CodeBadInput, "attachment name is required")
		}
		if len(a.Content) > maxSendAttachmentByte {
			return nil, errCode(CodeBadInput, "text attachment exceeds 64 KiB limit")
		}
		out = append(out, SendTextAttachment{
			Name:    name,
			Mime:    clipText(strings.TrimSpace(a.Mime), 80),
			Content: a.Content,
		})
	}
	return out, nil
}

func parseSendFileRefs(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > maxSendFileRefs {
		return nil, errCode(CodeBadInput, "too many file references")
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, r := range raw {
		clean, err := sanitizeRelPath(r)
		if err != nil || clean == "" {
			return nil, errCode(CodeBadInput, "invalid file reference path")
		}
		if seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out, nil
}

func (s *Service) sessionManageExt() (SessionManageExtensions, error) {
	src, err := s.source()
	if err != nil {
		return nil, err
	}
	ext, ok := src.(SessionManageExtensions)
	if !ok {
		return nil, errCode(CodeUnavailable, "session management is not available")
	}
	return ext, nil
}

func (s *Service) doRenameSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		SessionID string `json:"sessionId"`
		Title     string `json:"title"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	if err := requireSessionID(in.SessionID); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, errCode(CodeBadInput, "title is required")
	}
	title = clipRunesSafe(title, maxSessionTitleRunes)
	ext, err := s.sessionManageExt()
	if err != nil {
		return nil, err
	}
	sum, err := ext.RenameSession(ctx, in.SessionID, title)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	sum = sanitizeSummary(sum)
	s.SourceEvent(sum.ID, SourceEvent{Type: EventUpdate, Summary: sum})
	return map[string]any{"session": sum}, nil
}

func (s *Service) doPinSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		SessionID string `json:"sessionId"`
		Pinned    bool   `json:"pinned"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	if err := requireSessionID(in.SessionID); err != nil {
		return nil, err
	}
	ext, err := s.sessionManageExt()
	if err != nil {
		return nil, err
	}
	sum, err := ext.PinSession(ctx, in.SessionID, in.Pinned)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	sum = sanitizeSummary(sum)
	s.SourceEvent(sum.ID, SourceEvent{Type: EventUpdate, Summary: sum})
	return map[string]any{"session": sum}, nil
}

func (s *Service) doArchiveSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		SessionID string `json:"sessionId"`
		Archived  bool   `json:"archived"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	if err := requireSessionID(in.SessionID); err != nil {
		return nil, err
	}
	ext, err := s.sessionManageExt()
	if err != nil {
		return nil, err
	}
	sum, err := ext.ArchiveSession(ctx, in.SessionID, in.Archived)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	sum = sanitizeSummary(sum)
	s.SourceEvent(sum.ID, SourceEvent{Type: EventUpdate, Summary: sum})
	return map[string]any{"session": sum}, nil
}

func (s *Service) doDeleteSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var in sessionIDParams
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	if err := requireSessionID(in.SessionID); err != nil {
		return nil, err
	}
	ext, err := s.sessionManageExt()
	if err != nil {
		return nil, err
	}
	if err := ext.DeleteSession(ctx, in.SessionID); err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"sessionId": in.SessionID, "deleted": true}, nil
}

func (s *Service) doResolveRecovery(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		SessionID string `json:"sessionId"`
		Decision  string `json:"decision"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	if err := requireSessionID(in.SessionID); err != nil {
		return nil, err
	}
	in.Decision = strings.TrimSpace(in.Decision)
	switch in.Decision {
	case "new-native", "rollback-switch", "abandon":
	default:
		return nil, errCode(CodeBadInput, "decision must be new-native, rollback-switch, or abandon")
	}
	ext, err := s.sessionManageExt()
	if err != nil {
		return nil, err
	}
	sum, err := ext.ResolveRecovery(ctx, in.SessionID, in.Decision)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	sum = sanitizeSummary(sum)
	s.SourceEvent(sum.ID, SourceEvent{Type: EventUpdate, Summary: sum})
	return map[string]any{"session": sum}, nil
}

func (s *Service) doRewindSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var in RewindSessionReq
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	if err := requireSessionID(in.SessionID); err != nil {
		return nil, err
	}
	in.MessageID = strings.TrimSpace(in.MessageID)
	in.EditText = strings.TrimSpace(in.EditText)
	if len(in.EditText) > maxSendText {
		return nil, errCode(CodeBadInput, "editText is too long")
	}
	ext, err := s.sessionManageExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.RewindSession(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func clipRunesSafe(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
