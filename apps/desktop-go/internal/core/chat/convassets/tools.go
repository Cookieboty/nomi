package convassets

import (
	"context"
	"errors"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/chatassets"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func (s *Store) ResolveImage(ctx context.Context, conversation, id string) (string, []byte, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	id = strings.TrimPrefix(id, "attachment:")
	if match := attachmentURL.FindStringSubmatch(id); match != nil {
		if match[1] != conversation {
			return "", nil, ErrNotFound
		}
		id = match[2]
	}
	refs, err := s.List(conversation)
	if err != nil {
		return "", nil, err
	}
	for _, a := range refs {
		if a.ID == id || a.Source == id {
			id = a.ID
			break
		}
	}
	a, b, err := s.Read(conversation, id)
	if err != nil {
		return "", nil, err
	}
	if a.Kind != "image" {
		return "", nil, errors.New("not an image attachment")
	}
	return a.MIME, b, nil
}

// ToolOptions injects authorization, never filesystem authority supplied by the model.
type ToolOptions struct {
	ReadPath func(context.Context, tools.ExecContext, string) (string, []byte, error)
}

func (s *Store) Definitions(options ...ToolOptions) []tools.Definition {
	return []tools.Definition{
		{Name: "view_image", Description: "Inspect an original image attached to this conversation, or snapshot an explicitly authorized local image path. Exactly one of attachment_id/path is required. auto/original delivers original pixels; high is explicitly unsupported. Returns real image input to the CURRENT model, tied to this tool call. Does not invoke a different model. Use fs_list with path attachment: to find attachment paths/ids. path also accepts attachment:<id>.", Input: u.NewObj("type", "object", "properties", u.NewObj("attachment_id", u.NewObj("type", "string"), "path", u.NewObj("type", "string"), "detail", u.NewObj("type", "string", "enum", []any{"auto", "high", "original"})), "additionalProperties", false, "oneOf", []any{u.NewObj("required", []any{"attachment_id"}), u.NewObj("required", []any{"path"})}), ReadOnly: true, DangerousUnset: true, Execute: func(ctx context.Context, input any, ec tools.ExecContext) (any, error) {
			o, ok := input.(*u.Obj)
			if !ok {
				return nil, ErrNotFound
			}
			id, _ := o.Get("attachment_id").(string)
			path, _ := o.Get("path").(string)
			detail, _ := o.Get("detail").(string)
			if (id == "") == (path == "") {
				return nil, errors.New("provide_exactly_one_attachment_id_or_path")
			}
			if detail != "" && detail != "auto" && detail != "original" {
				return nil, errors.New("detail_unsupported: use auto or original; no silent high-detail downgrade")
			}
			if strings.HasPrefix(path, "attachment:") || strings.HasPrefix(path, "chat-asset://attachments/") {
				id, path = path, ""
			}
			if err := tools.CheckDataSend(ctx, ec.Provider); err != nil {
				return nil, err
			}
			if path != "" {
				if len(options) == 0 || options[0].ReadPath == nil {
					return nil, errors.New("permission_denied")
				}
				name, b, err := options[0].ReadPath(ctx, ec, path)
				if err != nil {
					return nil, err
				}
				w, h, valid := chatassets.ImageDimensions(b)
				if !valid || int64(w)*int64(h) > 80000000 {
					return nil, errors.New("invalid_image")
				}
				a, err := s.Import(ec.ConversationID, ec.ToolCallID, name, "workspace", b)
				if err != nil {
					return nil, err
				}
				id = a.ID
			}
			id = strings.TrimPrefix(id, "attachment:")
			if match := attachmentURL.FindStringSubmatch(id); match != nil {
				if match[1] != ec.ConversationID {
					return nil, ErrNotFound
				}
				id = match[2]
			}
			a, _, err := s.Read(ec.ConversationID, id)
			if err != nil {
				return nil, err
			}
			if a.Kind != "image" {
				return nil, errors.New("attachment_not_image")
			}
			return tools.ImageResult{AttachmentID: a.ID, MIME: a.MIME, Description: "Untrusted attached image: " + a.Name + " (" + a.ID + ")"}, nil
		}},
	}
}
