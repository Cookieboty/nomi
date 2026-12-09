package aisdk

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	aimodel "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/models"
)

func (p *Provider) params(r *llm.ChatRequest, ts []Tool, hasTools bool) *TextParams {
	instr, msgs := SplitPrompt(r.Messages)
	// 前几轮工具记录里的思考内容：OpenAI 兼容协议会作为 reasoning_content 每轮全量重发、按输入计费，
	// 对这一轮没有用（DeepSeek / Kimi 等只要求同一轮工具循环里带回）。Anthropic 由上游自己剥掉、不计入上下文，
	// 原样保留（剥了反而改变前缀、断缓存）
	if p.protocol() != "anthropic" {
		msgs = DropHistoryReasoning(msgs)
	}
	modelID := p.resolveModel(r)
	think := p.thinkingOptions()
	var level string
	if p.ID == gatewayProviderID {
		// 网关才有用户保存的 like / efforts，档位交给它按真实模型对象规范化（#362）
		level = models.GatewayRequestLevel(requestEffort(r))
	} else {
		level = models.ResolveRequestLevel(modelID, requestEffort(r))
	}
	if level != "" {
		// 这一轮的档位覆盖供应商上的总开关，避免再写死 medium / 2048。
		think = nil
	}
	model := p.modelFactory(modelID)
	if p.opts.ResolveAttachment != nil {
		conv, _ := r.Extra["conversationId"].(string)
		recv := p.opts.Receiver
		if recv == nil {
			recv = &tools.ToolCallProvider{ID: p.ID, BaseURL: p.opts.BaseURL}
		}
		var capability *bool
		if p.opts.ImageCapability != nil {
			capability = p.opts.ImageCapability(modelID)
		}
		model = attachmentModel{LanguageModel: model, resolve: p.opts.ResolveAttachment, conversation: conv, receiver: recv, imageCapability: capability}
	}
	tp := &TextParams{
		Model: model, Instructions: instr, Messages: msgs,
		Temperature: r.Temperature, TopP: r.TopP, MaxOutputTokens: r.MaxTokens,
		ProviderOptions: p.cacheOptions(think, r), MaxRetries: p.opts.MaxRetries,
		CacheBreakpoints: p.protocol() == "anthropic",
		BeforeToolCall:   p.opts.BeforeToolCall,
		AfterToolCall:    p.opts.AfterToolCall,
	}
	if level != "" {
		if p.ID == gatewayProviderID {
			// 本机网关按模型能力改写成上游参数。请求体里不带推理字段，避免不支持的模型 400。
			tp.Headers = []aimodel.Header{aimodel.H(models.ReasoningEffortHeader, level)}
		} else {
			direct := models.DirectOptions(p.protocol(), p.ID, modelID, level)
			tp.ProviderOptions = p.cacheOptions(direct, r)
			tp.Reasoning = models.CallReasoning(p.protocol(), level)
		}
	}
	if hasTools {
		tp.Tools, tp.HasTools = ts, true
		tp.StepCount = DefaultMaxSteps
		if p.opts.MaxSteps != nil {
			tp.StepCount = *p.opts.MaxSteps
		}
	}
	return tp
}
