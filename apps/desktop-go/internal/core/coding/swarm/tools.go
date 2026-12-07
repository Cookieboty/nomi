package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func mustSchema(s string) *util.Obj {
	v, err := util.ParseString(s)
	if err != nil {
		panic(err)
	}
	return v.(*util.Obj)
}

func toJSONObj(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	parsed, err := util.ParseString(string(b))
	if err != nil {
		return v
	}
	return parsed
}

const (
	proposeSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"title":{"type":"string","minLength":1,"maxLength":120,"description":"蜂群任务简短标题"},"goal":{"type":"string","minLength":1,"maxLength":4000,"description":"蜂群要完成的总目标"},"summary":{"type":"string","minLength":1,"maxLength":2000,"description":"向用户解释为什么值得拆成并行/互审蜂群以及怎么分工"},"workers":{"type":"array","minItems":1,"maxItems":6,"description":"建议组建的成员角色列表","items":{"type":"object","properties":{"name":{"type":"string","minLength":1,"maxLength":24,"description":"英文短代号，如 frontend、backend、reviewer"},"role":{"type":"string","minLength":1,"maxLength":80,"description":"角色职责，如 前端开发、单测与安全审查"},"cli":{"type":"string","description":"可选指定 CLI（claude/codex/gemini/grok），留空自动选"},"source":{"type":"string","enum":["local","official","thirdParty"],"description":"可选模型来源（本机登录 / 官方账号 / 第三方网关）"},"model":{"type":"string","description":"可选指定模型 ID"},"reasoning_effort":{"type":"string","description":"可选思考深度（minimal/low/medium/high/xhigh/max/ultra）"},"workspace_mode":{"type":"string","enum":["inherit","worktree"],"description":"只读审查填 inherit，写代码填 worktree"}},"required":["name","role","workspace_mode"],"additionalProperties":false}}},"required":["title","goal","summary","workers"],"additionalProperties":false}`
	addWorkerSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"name":{"type":"string","minLength":1,"maxLength":24,"description":"成员英文短代号（小写字母/数字/连字符），如 coder、reviewer"},"role":{"type":"string","minLength":1,"maxLength":80,"description":"成员职责描述"},"kind":{"type":"string","enum":["coding","review","research","prd"],"description":"任务类型（coding/review/research/prd），供 Nomi 自动路由最合适的 CLI 与模型"},"complexity":{"type":"string","enum":["complex","simple"],"description":"任务复杂度（complex=重攻坚/架构，simple=轻量/简单修改），不填按默认"},"cli":{"type":"string","description":"通常留空由 Nomi 按任务类型与复杂度路由自动分配；仅在需强行指定特定 CLI 时填写"},"source":{"type":"string","enum":["local","official","thirdParty"],"description":"可选指定来源，通常留空走自动路由"},"account_id":{"type":"string","description":"可选指定官方账号 ID"},"model":{"type":"string","description":"可选指定模型，通常留空走自动路由"},"reasoning_effort":{"type":"string","description":"可选指定思考深度"},"workspace_mode":{"type":"string","enum":["inherit","worktree"],"description":"只读任务用 inherit；需要改文件务必用 worktree 以避免冲突"},"brief":{"type":"string","minLength":1,"maxLength":4000,"description":"交代给该成员的具体任务、完成标准和协作用法"}},"required":["name","role","workspace_mode","brief"],"additionalProperties":false}`
	boardPostSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"content":{"type":"string","minLength":1,"maxLength":8000,"description":"发到消息板的内容；可用 @成员名 唤醒对应成员"},"kind":{"type":"string","enum":["brief","update","review","handoff","question","decision","system"],"description":"消息类型，默认 decision"}},"required":["content"],"additionalProperties":false}`
	emptyObjSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{},"additionalProperties":false}`
	mergeSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"force":{"type":"boolean","description":"可选：当所有成员均未处于 worktree 隔离模式且已确认无需自动合并或已手工合入子仓库分支时，传 true 显式收口"}},"additionalProperties":false}`
	stopSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"worker_name":{"type":"string","description":"可选：只停止指定成员；留空则停止整个蜂群"}},"additionalProperties":false}`
	notifyPeerSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"to_conversation_id":{"type":"string","minLength":1,"description":"目标主 Nomi 对话 ID（需先通过 swarm_list_nomi_peers 获取已联结或同工作区「可被蜂群」的对话）"},"title":{"type":"string","maxLength":120,"description":"可选通知标题"},"content":{"type":"string","minLength":1,"maxLength":4000,"description":"单向通知或交接给目标主 Nomi 的清晰上下文、结果摘要与待办建议"},"kind":{"type":"string","enum":["handoff","info","request"],"description":"通知类型：handoff=交接，info=同步进展，request=请求协作"}},"required":["to_conversation_id","content"],"additionalProperties":false}`
	consultPeerSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"to_conversation_id":{"type":"string","minLength":1,"description":"已联结或同工作区已开启「可被蜂群」的目标主 Nomi 对话 ID"},"question":{"type":"string","minLength":1,"maxLength":2000,"description":"向对方确认的只读问题（如当前接口约定、实现现状、背景决策等）"}},"required":["to_conversation_id","question"],"additionalProperties":false}`
	handoffPeerSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"to_conversation_id":{"type":"string","minLength":1,"description":"目标主 Nomi 对话 ID（需已联结或同工作区已开启「可被蜂群」）"},"title":{"type":"string","maxLength":120,"description":"可选交接主题"},"content":{"type":"string","minLength":1,"maxLength":4000,"description":"阶段成果、改动文件清单与明确待接手指令（目标空闲将自动唤醒续接，繁忙则自动排队合批）"}},"required":["to_conversation_id","content"],"additionalProperties":false}`

	mcpReadBoardSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"since_seq":{"type":"number","description":"只读 seq 大于该值的消息，默认 0"},"limit":{"type":"number","description":"最多返回几条消息，默认 30"}},"additionalProperties":false}`
	mcpPostSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"content":{"type":"string","minLength":1,"maxLength":8000,"description":"发送给队友或 @coordinator 的消息内容"},"kind":{"type":"string","enum":["update","review","handoff","question"],"description":"消息类型，默认 update"}},"required":["content"],"additionalProperties":false}`
	mcpReportSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"summary":{"type":"string","minLength":1,"maxLength":4000,"description":"完成情况与验证结论摘要"},"changed_files":{"type":"array","items":{"type":"string"},"description":"改动过的文件相对路径列表"}},"required":["summary"],"additionalProperties":false}`
)

// CoordinatorTools 返回供主对话 Nomi 使用的蜂群协调器工具。
func (s *Service) CoordinatorTools() []tools.Definition {
	resolveActive := func(ec tools.ExecContext) (*Session, error) {
		convID := strings.TrimSpace(ec.ConversationID)
		if convID == "" {
			return nil, errors.New("当前对话不支持蜂群操作")
		}
		sess := s.GetByConversation(convID)
		if sess == nil {
			return nil, errors.New("当前对话还没有启动蜂群，请先调用 swarm_propose 征得用户同意或让用户开启蜂群")
		}
		return sess, nil
	}

	return []tools.Definition{
		{
			Name: "swarm_propose",
			Description: "当用户提出适合拆分为多个并行角色或需要实现+独立交叉审查的复杂任务时，调用此工具向用户展示蜂群组建确认卡。" +
				"绝不要擅自启动蜂群：必须等用户点击确认后才生效；若用户拒绝，请按普通对话逐步完成。",
			Input:          mustSchema(proposeSchema),
			DangerousUnset: true,
			Execute: func(ctx context.Context, in any, ec tools.ExecContext) (any, error) {
				o, _ := in.(*util.Obj)
				if o == nil {
					return nil, errors.New("invalid input")
				}
				convID := strings.TrimSpace(ec.ConversationID)
				if convID == "" {
					return util.NewObj("accepted", false, "reason", "no_conversation"), nil
				}
				var workers []ProposedWorker
				if raw, ok := o.Get("workers").([]any); ok {
					for _, x := range raw {
						wo, _ := x.(*util.Obj)
						if wo == nil {
							continue
						}
						workers = append(workers, ProposedWorker{
							Name:            util.Str(wo.Get("name")),
							Role:            util.Str(wo.Get("role")),
							CLI:             util.Str(wo.Get("cli")),
							Source:          util.Str(wo.Get("source")),
							Model:           util.Str(wo.Get("model")),
							ReasoningEffort: util.Str(wo.Get("reasoning_effort")),
							WorkspaceMode:   util.Str(wo.Get("workspace_mode")),
						})
					}
				}
				accepted, sess, err := s.Propose(ctx, ProposalInput{
					ConversationID:   convID,
					ProjectID:        strings.TrimSpace(ec.ProjectID),
					Title:            util.Str(o.Get("title")),
					Goal:             util.Str(o.Get("goal")),
					Summary:          util.Str(o.Get("summary")),
					SuggestedWorkers: workers,
				})
				if err != nil {
					return nil, err
				}
				if !accepted {
					return util.NewObj("accepted", false, "message", "用户选择按普通对话逐步执行，请直接继续处理。"), nil
				}
				return util.NewObj("accepted", true, "swarm", toJSONObj(sess),
					"message", "用户已同意启动蜂群，请立即调用 swarm_add_worker 并行拉起成员。"), nil
			},
		},
		{
			Name: "swarm_add_worker",
			Description: "向当前对话的活跃蜂群添加并启动一名具名协作 Agent 成员（支持指定不同 CLI 或由系统按偏好自动分配，写代码请使用 workspace_mode=worktree，只读审查用 inherit）。",
			Input:          mustSchema(addWorkerSchema),
			DangerousUnset: true,
			Execute: func(ctx context.Context, in any, ec tools.ExecContext) (any, error) {
				o, _ := in.(*util.Obj)
				if o == nil {
					return nil, errors.New("invalid input")
				}
				sess, err := resolveActive(ec)
				if err != nil {
					return nil, err
				}
				w, err := s.AddWorker(ctx, sess.ID, AddWorkerInput{
					Name:            util.Str(o.Get("name")),
					Role:            util.Str(o.Get("role")),
					Kind:            util.Str(o.Get("kind")),
					Complexity:      util.Str(o.Get("complexity")),
					CLI:             util.Str(o.Get("cli")),
					Source:          util.Str(o.Get("source")),
					AccountID:       util.Str(o.Get("account_id")),
					Model:           util.Str(o.Get("model")),
					ReasoningEffort: util.Str(o.Get("reasoning_effort")),
					WorkspaceMode:   util.Str(o.Get("workspace_mode")),
					Brief:           util.Str(o.Get("brief")),
				})
				if err != nil {
					return nil, err
				}
				return toJSONObj(w), nil
			},
		},
		{
			Name: "swarm_board_post",
			Description: "以主控（coordinator）身份在蜂群共享消息板发帖，使用 @成员名 可自动唤醒空闲中的成员继续执行或响应审查。",
			Input:          mustSchema(boardPostSchema),
			DangerousUnset: true,
			Execute: func(_ context.Context, in any, ec tools.ExecContext) (any, error) {
				o, _ := in.(*util.Obj)
				if o == nil {
					return nil, errors.New("invalid input")
				}
				sess, err := resolveActive(ec)
				if err != nil {
					return nil, err
				}
				kind := util.Str(o.Get("kind"))
				if kind == "" {
					kind = KindDecision
				}
				post, err := s.PostMessage(sess.ID, "coordinator", kind, util.Str(o.Get("content")), nil)
				if err != nil {
					return nil, err
				}
				return toJSONObj(post), nil
			},
		},
		{
			Name:           "swarm_status",
			Description:    "查询当前对话蜂群中各成员的状态、改动文件、轮次、用量以及最新共享消息板内容。",
			Input:          mustSchema(emptyObjSchema),
			DangerousUnset: true,
			Execute: func(_ context.Context, _ any, ec tools.ExecContext) (any, error) {
				sess, err := resolveActive(ec)
				if err != nil {
					return nil, err
				}
				return toJSONObj(sess), nil
			},
		},
		{
			Name:           "swarm_merge",
			Description:    "在所有 worktree 成员完成并审查通过后，创建主工作区检查点并将改动收口合并回主工作区。",
			Input:          mustSchema(mergeSchema),
			DangerousUnset: true,
			Execute: func(ctx context.Context, in any, ec tools.ExecContext) (any, error) {
				sess, err := resolveActive(ec)
				if err != nil {
					return nil, err
				}
				force := false
				if o, _ := in.(*util.Obj); o != nil {
					force, _ = o.Get("force").(bool)
				}
				res, err := s.MergeWorktreesWithOptions(ctx, sess.ID, MergeOptions{Force: force})
				if err != nil {
					return nil, err
				}
				return toJSONObj(res), nil
			},
		},
		{
			Name:           "swarm_stop",
			Description:    "停止指定蜂群成员，或结束整个蜂群协作。",
			Input:          mustSchema(stopSchema),
			DangerousUnset: true,
			Execute: func(_ context.Context, in any, ec tools.ExecContext) (any, error) {
				sess, err := resolveActive(ec)
				if err != nil {
					return nil, err
				}
				o, _ := in.(*util.Obj)
				workerName := ""
				if o != nil {
					workerName = util.Str(o.Get("worker_name"))
				}
				updated, err := s.Stop(sess.ID, workerName)
				if err != nil {
					return nil, err
				}
				return toJSONObj(updated), nil
			},
		},
		{
			Name:           "swarm_list_nomi_peers",
			Description:    "列出当前对话被授权协作的主 Nomi 对话列表：包括用户通过 @ 显式联结的对话，以及同一工作区下已开启「可被蜂群」的待命对话及其职责名片（未授权对话相互隔离不可见）。",
			Input:          mustSchema(emptyObjSchema),
			DangerousUnset: true,
			Execute: func(_ context.Context, _ any, ec tools.ExecContext) (any, error) {
				convID := strings.TrimSpace(ec.ConversationID)
				return toJSONObj(s.DiscoverablePeers(convID, strings.TrimSpace(ec.ProjectID))), nil
			},
		},
		{
			Name:           "swarm_consult_nomi",
			Description:    "向已联结或同工作区「可被蜂群」的目标主 Nomi 发起同步只读问询：直接读取对方上下文与结论并返回答案，零副作用、不打断用户当前操作。",
			Input:          mustSchema(consultPeerSchema),
			DangerousUnset: true,
			Execute: func(ctx context.Context, in any, ec tools.ExecContext) (any, error) {
				convID := strings.TrimSpace(ec.ConversationID)
				if convID == "" {
					return nil, errors.New("当前对话不支持跨对话问询")
				}
				o, _ := in.(*util.Obj)
				if o == nil {
					return nil, errors.New("invalid input")
				}
				rec, err := s.ConsultPeer(ctx, convID, strings.TrimSpace(ec.ProjectID), util.Str(o.Get("to_conversation_id")), util.Str(o.Get("question")))
				if err != nil {
					return nil, err
				}
				return toJSONObj(rec), nil
			},
		},
		{
			Name:           "swarm_handoff_nomi",
			Description:    "将阶段成果或待办任务正式移交给已联结或同工作区「可被蜂群」的目标主 Nomi 自动唤醒续接（目标空闲时自动触发执行，正忙时进入信箱排队合批，超跳数上限自动转用户确认）。",
			Input:          mustSchema(handoffPeerSchema),
			DangerousUnset: true,
			Execute: func(_ context.Context, in any, ec tools.ExecContext) (any, error) {
				convID := strings.TrimSpace(ec.ConversationID)
				if convID == "" {
					return nil, errors.New("当前对话不支持跨对话续接")
				}
				o, _ := in.(*util.Obj)
				if o == nil {
					return nil, errors.New("invalid input")
				}
				note, err := s.NotifyPeer(NotifyPeerInput{
					FromConversationID: convID,
					FromProjectID:      strings.TrimSpace(ec.ProjectID),
					FromActor:          "coordinator",
					ToConversationID:   util.Str(o.Get("to_conversation_id")),
					Title:              util.Str(o.Get("title")),
					Content:            util.Str(o.Get("content")),
					Kind:               "handoff",
					AutoWake:           true,
				})
				if err != nil {
					return nil, err
				}
				return toJSONObj(note), nil
			},
		},
		{
			Name:           "swarm_notify_nomi",
			Description:    "向已联结或同工作区「可被蜂群」的主 Nomi 发送纯单向通知（仅在对方顶部收件箱显示、不自动触发对端执行）。如需对方自动接手执行请优先使用 swarm_handoff_nomi。",
			Input:          mustSchema(notifyPeerSchema),
			DangerousUnset: true,
			Execute: func(_ context.Context, in any, ec tools.ExecContext) (any, error) {
				convID := strings.TrimSpace(ec.ConversationID)
				if convID == "" {
					return nil, errors.New("当前对话不支持跨对话通知")
				}
				o, _ := in.(*util.Obj)
				if o == nil {
					return nil, errors.New("invalid input")
				}
				note, err := s.NotifyPeer(NotifyPeerInput{
					FromConversationID: convID,
					FromProjectID:      strings.TrimSpace(ec.ProjectID),
					FromActor:          "coordinator",
					ToConversationID:   util.Str(o.Get("to_conversation_id")),
					Title:              util.Str(o.Get("title")),
					Content:            util.Str(o.Get("content")),
					Kind:               util.Str(o.Get("kind")),
				})
				if err != nil {
					return nil, err
				}
				return toJSONObj(note), nil
			},
		},
	}
}

// WorkerMCPTools 返回通过 nomi-swarm MCP 暴露给各 CLI 成员的 3 个隔离工具。
func (s *Service) WorkerMCPTools() []tools.Definition {
	scopeOf := func(ctx context.Context) (swarmID, workerName string, err error) {
		tabID := strings.TrimSpace(igtools.RequesterOf(ctx))
		if tabID == "" {
			return "", "", errors.New("missing worker tab identity")
		}
		sid, wname, ok := s.ScopeForTab(tabID)
		if !ok {
			return "", "", errors.New("tab does not belong to any active swarm")
		}
		return sid, wname, nil
	}

	return []tools.Definition{
		{
			Name:           "swarm_read_board",
			Description:    "读取当前所属蜂群的目标、队友状态以及共享消息板记录（不可跨蜂群读取）。",
			Input:          mustSchema(mcpReadBoardSchema),
			DangerousUnset: true,
			Execute: func(ctx context.Context, in any, _ tools.ExecContext) (any, error) {
				sid, _, err := scopeOf(ctx)
				if err != nil {
					return nil, err
				}
				sinceSeq, limit := 0, 30
				if o, ok := in.(*util.Obj); ok && o != nil {
					if v, ok := o.Get("since_seq").(float64); ok {
						sinceSeq = int(v)
					}
					if v, ok := o.Get("limit").(float64); ok && int(v) > 0 {
						limit = int(v)
					}
				}
				res, err := s.ReadBoard(sid, sinceSeq, limit)
				if err != nil {
					return nil, err
				}
				return toJSONObj(res), nil
			},
		},
		{
			Name:           "swarm_post_message",
			Description:    "向当前蜂群共享消息板发送消息；可用 @队友名 或 @coordinator 通知对应成员。",
			Input:          mustSchema(mcpPostSchema),
			DangerousUnset: true,
			Execute: func(ctx context.Context, in any, _ tools.ExecContext) (any, error) {
				sid, wname, err := scopeOf(ctx)
				if err != nil {
					return nil, err
				}
				o, _ := in.(*util.Obj)
				if o == nil {
					return nil, errors.New("invalid input")
				}
				kind := util.Str(o.Get("kind"))
				if kind == "" {
					kind = KindUpdate
				}
				post, err := s.PostMessage(sid, wname, kind, util.Str(o.Get("content")), nil)
				if err != nil {
					return nil, err
				}
				return toJSONObj(post), nil
			},
		},
		{
			Name:           "swarm_report_done",
			Description:    "向蜂群提交你负责部分的完成总结与改动文件列表，并通知 @coordinator。",
			Input:          mustSchema(mcpReportSchema),
			DangerousUnset: true,
			Execute: func(ctx context.Context, in any, _ tools.ExecContext) (any, error) {
				sid, wname, err := scopeOf(ctx)
				if err != nil {
					return nil, err
				}
				o, _ := in.(*util.Obj)
				if o == nil {
					return nil, errors.New("invalid input")
				}
				var files []string
				if raw, ok := o.Get("changed_files").([]any); ok {
					for _, x := range raw {
						if fs, ok := x.(string); ok && strings.TrimSpace(fs) != "" {
							files = append(files, strings.TrimSpace(fs))
						}
					}
				}
				post, err := s.ReportDone(sid, wname, util.Str(o.Get("summary")), files)
				if err != nil {
					return nil, err
				}
				return toJSONObj(post), nil
			},
		},
	}
}
