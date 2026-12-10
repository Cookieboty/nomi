package aisdk

import (
	"context"
	"errors"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/llm"
)

const AttachmentPrefix = "conversation-attachment:"

// ErrAttachmentMissing 表示这条引用在本机已经找不到原件：加附件索引之前的会话不记图片 / 文件，
// 或者原件被清理过。它是「少一张图」，不是「这一轮不能发」。
var ErrAttachmentMissing = errors.New("attachment_missing")

type AttachmentResolver func(context.Context, string, string) (string, []byte, error)

type attachmentModel struct {
	llm.LanguageModel
	resolve         AttachmentResolver
	conversation    string
	receiver        *tools.ToolCallProvider
	imageCapability *bool
}

func (m attachmentModel) prepare(ctx context.Context, o llm.CallOptions) (llm.CallOptions, error) {
	o.Prompt = append([]llm.Message(nil), o.Prompt...)
	var total int
	var resolve func(llm.Part) (llm.Part, error)
	resolve = func(p llm.Part) (llm.Part, error) {
		if p.Output != nil {
			output := *p.Output
			output.Content = append([]llm.Part(nil), output.Content...)
			p.Output = &output
			for i, c := range output.Content {
				v, e := resolve(c)
				if e != nil {
					return p, e
				}
				output.Content[i] = v
			}
		}
		ref := p.Data.Base64
		if p.Type == "file" && strings.HasPrefix(p.MediaType, "image/") && m.imageCapability != nil && !*m.imageCapability {
			return p, errors.New("current_model_does_not_support_images")
		}
		if p.Type != "file" || !strings.HasPrefix(ref, AttachmentPrefix) {
			return p, nil
		}
		if m.resolve == nil || m.conversation == "" {
			return p, errors.New("attachment resolver unavailable")
		}
		ctx = tools.WithConversation(ctx, m.conversation)
		if err := tools.CheckDataSend(ctx, m.receiver); err != nil {
			return p, err
		}
		mime, b, err := m.resolve(ctx, m.conversation, strings.TrimPrefix(ref, AttachmentPrefix))
		if err != nil {
			// 缺原件只降级掉这一张图：整轮请求不能因为一条历史引用就打哑。
			// 撤销（conversation_deleted）、完整性错误、数据外发未确认都照旧失败。
			if errors.Is(err, ErrAttachmentMissing) {
				return llm.Part{Type: "text", Text: "[attached image unavailable on this machine: " + ref + "]"}, nil
			}
			return p, err
		}
		if !strings.HasPrefix(mime, "image/") {
			return p, errors.New("attachment is not an image")
		}
		total += len(b)
		if total > 24<<20 {
			return p, errors.New("active image budget exceeded; compact history or read selected images")
		}
		p.MediaType = mime
		p.Data = llm.FileData{Type: "data", Bytes: b}
		return p, nil
	}
	for i, msg := range o.Prompt {
		msg.Parts = append([]llm.Part(nil), msg.Parts...)
		for j, p := range msg.Parts {
			v, err := resolve(p)
			if err != nil {
				return o, err
			}
			msg.Parts[j] = v
		}
		o.Prompt[i] = msg
	}
	return o, nil
}
func (m attachmentModel) DoGenerate(ctx context.Context, o llm.CallOptions) (*llm.GenerateResult, error) {
	o, err := m.prepare(ctx, o)
	if err != nil {
		return nil, err
	}
	return m.LanguageModel.DoGenerate(ctx, o)
}
func (m attachmentModel) DoStream(ctx context.Context, o llm.CallOptions) (*llm.StreamResult, error) {
	o, err := m.prepare(ctx, o)
	if err != nil {
		return nil, err
	}
	return m.LanguageModel.DoStream(ctx, o)
}
