package pluginaichat

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jeanhua/AniaBot/bot/component/agenthook"
	"github.com/jeanhua/AniaBot/bot/component/aichat"
	"github.com/jeanhua/AniaBot/bot/component/llmtool"
	"github.com/jeanhua/AniaBot/common/bot"
	"github.com/jeanhua/AniaBot/common/model/message"
)

// historyLoadTimeout 会话历史回放的超时：getChat 在持有会话锁时执行，
// 必须避免 DB 卡住把会话永久占死。
const historyLoadTimeout = 15 * time.Second

// activeRequest 一个会话当前在跑的请求：取消函数 + 触发者（/stop 权限判定）。
// 取消函数是整条请求（含后续排队批次）的总开关，/stop 与锁丢失都经它中止。
//
// start/stage 供 /status 展示进度：start 为本次事件开始处理的时刻（跨批次的
// 总起点），stage 为最近一次处理阶段（等待模型回复 / 处理工具调用 <名> 等）。
// 两者都在请求生命周期内被并发写入（工具门禁在并行工具协程里调用），故加锁。
type activeRequest struct {
	cancel    context.CancelFunc
	requester message.QID

	start time.Time

	mu      sync.Mutex
	stage   string
	stageAt time.Time
}

// newActiveRequest 构造活跃请求记录；start 为零值时取当前时刻。
// 多批次排空循环里每批新建一条记录，但 start 沿用一个事件的总起点，
// /status 展示的「已持续」才是整条请求链的时长而非单批时长。
func newActiveRequest(cancel context.CancelFunc, requester message.QID, start time.Time) *activeRequest {
	if start.IsZero() {
		start = time.Now()
	}
	return &activeRequest{cancel: cancel, requester: requester, start: start}
}

// setStage 更新处理阶段（stage 为空或与当前相同时不动，避免高频回调反复取锁写值）。
func (ar *activeRequest) setStage(stage string) {
	if ar == nil || stage == "" {
		return
	}
	ar.mu.Lock()
	if ar.stage == stage {
		ar.mu.Unlock()
		return
	}
	ar.stage = stage
	ar.stageAt = time.Now()
	ar.mu.Unlock()
}

// stageSnapshot 读取当前处理阶段与更新时刻。
func (ar *activeRequest) stageSnapshot() (string, time.Time) {
	if ar == nil {
		return "", time.Time{}
	}
	ar.mu.Lock()
	defer ar.mu.Unlock()
	return ar.stage, ar.stageAt
}

// updateSessionStage 更新指定会话活跃请求的处理阶段（无活跃请求时静默忽略）。
func (p *AIChatPlugin) updateSessionStage(key, stage string) {
	if v, ok := p.activeContexts.Load(key); ok {
		if ar, ok := v.(*activeRequest); ok {
			ar.setStage(stage)
		}
	}
}

// stopRequest 停止指定会话的 AI 请求。by 为发起停止的用户，isAdmin 表示
// 管理员豁免；仅触发本次请求的用户或管理员有权停止（群聊里任何人都能
// /stop 会让刷屏者随意打断他人请求，且会连带丢弃他人排队中的消息）。
// 返回 (stopped, deniedReason)：deniedReason 非空表示因权限被拒绝。
func (p *AIChatPlugin) stopRequest(id message.QID, isGroup bool, by message.QID, isAdmin bool) (bool, string) {
	key := sessionKey(id, isGroup)
	v, ok := p.activeContexts.Load(key)
	if !ok {
		return false, ""
	}
	ar, ok := v.(*activeRequest)
	if !ok || ar == nil {
		return false, ""
	}
	if !isAdmin && ar.requester != message.FromUint64(0) && by != ar.requester {
		return false, "只有触发本次请求的用户或管理员可以停止 AI 响应"
	}
	// 只有移除成功才取消：并发 /stop 或请求正常结束时不能误伤新请求
	if !p.activeContexts.CompareAndDelete(key, ar) {
		return false, ""
	}
	ar.cancel()
	return true, ""
}

// setActiveContext 设置活跃的请求上下文
func (p *AIChatPlugin) setActiveContext(id message.QID, isGroup bool, ar *activeRequest) {
	p.activeContexts.Store(sessionKey(id, isGroup), ar)
}

// clearActiveContext 清除活跃的请求上下文
func (p *AIChatPlugin) clearActiveContext(id message.QID, isGroup bool) {
	p.activeContexts.Delete(sessionKey(id, isGroup))
}

// batchRequester 取一批消息里最后一位真实发言者（跳过子代理结果等合成消息），
// 作为 /stop 权限判定的对象；全为合成消息时返回 0（仅管理员可停止）。
func batchRequester(batch []message.Message) message.QID {
	for i := len(batch) - 1; i >= 0; i-- {
		if uid := batch[i].Sender.UserId; uid != message.FromUint64(0) {
			return uid
		}
	}
	return message.FromUint64(0)
}

// 固定指引段：内容与具体会话无关、基本不变，统一排在每会话不同的【当前对话
// 场景】之前。好处有两个：一是提示词组织上「稳定内容在前、易变内容在后」；
// 二是场景段整体经 WithScenePrompt 注入在 available_skills 之后，固定指引排在
// 场景之前后，同平台同类型会话的 system prompt 公共前缀更长，上游前缀缓存
// 命中的部分更多。
const (
	memoryGuide = "\n\n【长期记忆】你拥有跨会话的长期记忆能力：对话中得知的用户称呼/偏好/重要信息、群里的约定或值得记住的事件，应主动调用 memory_save 保存；当对话涉及过去的事情或你不确定的背景时，先调用 memory_search 回忆；发现记忆有误、过时或与现有记忆重复时主动维护——用 memory_update 更正或合并（合并后删除多余条目），不必等用户开口，只有用户明确要求忘记时才整条删除。记忆仅在当前会话内可见。"

	knowledgeGuide = "\n\n【知识库】你拥有知识库检索能力：遇到需要查资料、或用户询问知识库中应有文档的问题时，先调用 kb_search 检索；若用户明确提供了值得长期保存的完整资料/教程，可调用 kb_add 记入当前会话的知识库。知识库含当前会话库与全局库，回答引用知识库内容时可说明出处。"

	// replySplitGuide 回复拆分指引：||| 在全部非流式发送路径上生效（主回复 /
	// send_message / 定时任务 / 主动互动 / 合并转发 / 面板试聊都会按它拆条）。
	replySplitGuide = "\n\n【消息拆分】需要把回复拆成多条消息时，用单独一行 ||| 作为分隔符（代码块内不生效）。一次建议不超过 3 条：拆出的每段应能独立表意，不要把一个句子拆到两条里；群聊超过 3 段会自动合并成一条合并转发，所以确实需要更多段时也可以一次写完。"

	// atGuide @ 指引：群聊且发送端支持真实 @ 段时才注入（走流式时全程只更新
	// 一条纯文本消息，没有 @ 段能力，注入反而让模型写出无法解析的占位符）。
	atGuide = "\n\n【@ 指引】需要 @ 某位群成员时，直接写占位符 [at:id:用户ID]：用户 ID 取该成员消息开头的 [nickname:昵称 id:用户ID] 里的 id（如 [at:id:qq:123456]），发送时会解析为真实的 @。同一段里可以写多个，不要编造 ID，不要 @ 自己，代码块内不解析。只在确实需要提醒某人时才 @，普通称呼直接写昵称即可。"
)

// guideOptions 按会话类型裁剪固定指引段。
type guideOptions struct {
	// orchestration 注入【任务编排与时间预算】：仅主会话（有 subagent/goal/
	// workflow/team/send_message 工具）。
	orchestration bool
	// reply 注入【消息拆分】：会真实发送回复的会话（主会话 / 定时任务 /
	// 主动互动 / 面板试聊）；子代理不直接发消息，不注入。
	reply bool
	// at 注入【@ 指引】：群聊且发送端能把占位符解析成真实 @ 段。
	at bool
}

// buildGuidePrompt 拼接固定指引段（长期记忆 / 知识库 / 任务编排 / 消息拆分 /
// @ 指引），排在【当前对话场景】之前。长期记忆与知识库段由对应管理器是否启用
// 决定（与会话实际注册的工具一致）；是否注入其余段落由会话类型决定。
func (p *AIChatPlugin) buildGuidePrompt(o guideOptions) string {
	var sb strings.Builder
	if p.memoryManager != nil {
		sb.WriteString(memoryGuide)
	}
	if p.knowledgeManager != nil {
		sb.WriteString(knowledgeGuide)
	}
	if o.orchestration {
		sb.WriteString(orchestrationGuide)
	}
	if o.reply {
		sb.WriteString(replySplitGuide)
	}
	if o.at {
		sb.WriteString(atGuide)
	}
	return sb.String()
}

// mainGuideOptions 主会话的固定指引组成：编排与拆分恒开；@ 指引只在群聊且
// 平台发送端支持时注入。
func (p *AIChatPlugin) mainGuideOptions(b bot.Bot, isGroup bool) guideOptions {
	return guideOptions{
		orchestration: true,
		reply:         true,
		at:            isGroup && !p.groupStreamEnabled(b),
	}
}

// groupStreamEnabled 主会话群聊回复是否会走流式通道：流式全程只更新一条纯文本
// 消息，无法携带 @ 段。与 newStreamReplyFor 的判定保持一致。
func (p *AIChatPlugin) groupStreamEnabled(b bot.Bot) bool {
	if !p.cfg.Stream.Enable || b == nil {
		return false
	}
	_, ok := b.(bot.StreamSender)
	return ok
}

// buildScenePrompt 生成当前对话场景描述，经 WithScenePrompt 注入 system prompt
// 末尾（排在 available_skills 与固定指引之后，保证 skills 与固定指引参与跨会话
// 共享的前缀缓存），让 AI 明确自己处于群聊还是私聊，以及消息
// [nickname:昵称 id:用户ID] 前缀中 id 的含义（用于 @人、填写定时任务 created_by
// 等场景）。这里只放每会话会变的内容，固定指引见 buildGuidePrompt。
func (p *AIChatPlugin) buildScenePrompt(b bot.Bot, id message.QID, isGroup bool) string {
	var sb strings.Builder
	sb.WriteString("\n\n【当前对话场景】\n")
	if isGroup {
		sb.WriteString("你正在一个群聊中与多位成员对话，会话 ID：" + id.String())
		if b != nil {
			if info, ok := b.GetGroupDetail(id); ok && info != nil {
				if info.GroupName != "" {
					sb.WriteString("，群名：" + info.GroupName)
				}
				if info.MemberCount > 0 {
					sb.WriteString(fmt.Sprintf("，成员 %d 人", info.MemberCount))
				}
			}
		}
	} else {
		sb.WriteString("你正在与一位用户私聊，对方 ID：" + id.String())
	}
	sb.WriteString("\n用户消息以 [nickname:昵称 id:用户ID] 开头，id 即该发言者在当前平台的用户 ID。")
	return sb.String()
}

// 会话场景段落 = 固定指引 + 场景描述，见 buildGuidePrompt / buildScenePrompt。

// orchestrationGuide 主会话的委派/时间预算指引：固定指引之一，排在场景描述
// 之前（子代理/定时任务的一次性会话不注入——它们没有 goal/task_handoff 工具，
// 生命周期由各自超时管理）。
const orchestrationGuide = `

【任务编排与时间预算】
1. 判断任务规模：预计需要 3 步以上工具调用、超过 1 分钟、或需要多轮搜索/调研/读写多文件时，不要在本轮逐个亲自做完——直接调用 subagent_run 委派给子代理后台执行；任务描述必须自包含（子代理看不到当前对话）。
2. 委派后不要等待、不要轮询：继续处理用户的其他问题，或者结束本轮。子代理完成后结果会自动回到本会话并触发你继续处理。
3. 多个互相独立的子任务，必须放在同一条回复里并行启动（一次调用多个 subagent_run），不要串行地一个一个等。
4. 主对话负责：理解需求、澄清歧义、拆解任务、委派、汇总结果、对外汇报；执行细节（搜索、读文件、写代码、长命令）尽量交给子代理/后台任务。
5. 时间预算：系统不会因为"跑得久"强行终止你；运行较久时会收到"收尾或转后台"的提醒。优先把剩余工作交给后台（调用 task_handoff 写明已完成、剩余工作与验收标准）并给出进度摘要，而不是草草结束。
6. 用户随时可能插话：你在工具循环中时，用户的新消息会以「【用户插话】」注入下一步输入，务必当轮纳入考虑并直接回应；来不及注入的会作为下一轮处理。不要假设用户必须等你。长任务执行到一半、有了值得让用户先知道的进展时（排查结论、阶段结果、开始一段耗时操作），用 send_message 主动同步一条；只发有信息量的节点，不要每步都汇报，也不要拿中途消息代替最终回复——发送后继续执行，最终回复仍要正常给出。
7. 跨多轮的长期目标（一轮做不完、但可分阶段自动推进）用 goal_create 建立目标，系统会在会话空闲时自动开启下一轮；每轮结束前判断目标是否真正达成——达成则 goal_update action=complete（附证据），未达成保持 active，无法继续则 action=blocked 说明原因。单轮可完成的任务不要建目标。
8. 多个子代理之间有先后依赖、需要分批并行时，用 workflow_run 一次编排 DAG（步骤自动并行/串行、结果自动回灌），不要自己逐个轮询；需要多人分工协作的长清单用 team_task_create/list/claim/complete 维护持久任务板，把任务 ID 写进 team_run 的指令里。team_run 是异步的（会返回团队与成员 ID），完成后结果自动回到会话；子代理/团队成员完成后如需补充追问，优先用 subagent_followup 基于原任务与已有结果继续，不必重新完整委派。`

// registerScopedTools 注册绑定当前会话的工具（定时任务 + 长期记忆）。
// 主会话与子代理的一次性会话共用（子代理拥有与主 AI 一致的会话级能力），
// 但不包含 subagent 工具自身——防止子代理递归委派。
func (p *AIChatPlugin) registerScopedTools(sessionExecutor *llmtool.SessionToolExecutor, id message.QID, isGroup bool) {
	// 注册定时任务管理工具，默认触发对象为当前会话（群聊/好友）
	if p.clockManager != nil {
		targetType := clockTargetFriend
		if isGroup {
			targetType = clockTargetGroup
		}
		for _, tool := range newClockTools(p.clockManager, targetType, id.String()) {
			sessionExecutor.RegisterSession(tool)
		}
	}
	// 注册长期记忆工具，scope 绑定当前会话（群聊 g:群号 / 私聊 f:QQ号），
	// 从机制上保证记忆不会跨会话泄露
	if p.memoryManager != nil {
		scope := "f:" + id.String()
		sessionDesc := "私聊（对方 ID " + id.String() + "）"
		if isGroup {
			scope = "g:" + id.String()
			sessionDesc = "群聊（会话 ID " + id.String() + "）"
		}
		for _, tool := range newMemoryTools(p.memoryManager, scope, sessionDesc) {
			sessionExecutor.RegisterSession(tool)
		}
	}
	// 注册知识库工具，scope 绑定当前会话；知识库检索同时覆盖该会话库与全局库
	if p.knowledgeManager != nil {
		scope := "f:" + id.String()
		sessionDesc := "私聊（对方 ID " + id.String() + "）"
		if isGroup {
			scope = "g:" + id.String()
			sessionDesc = "群聊（会话 ID " + id.String() + "）"
		}
		for _, tool := range newKnowledgeTools(p.knowledgeManager, scope, sessionDesc) {
			sessionExecutor.RegisterSession(tool)
		}
	}
	// 注册主动互动工具（proactive_create/list/cancel）：让 AI 自己预约「过一会儿
	// 主动说句话」，与定时任务的区别是到点仍要过闸门、也可以放弃；scope 绑定
	// 当前会话，不能跨会话安排发言
	if p.proactiveManager != nil {
		for _, tool := range newProactiveTools(p.proactiveManager, sessionKey(id, isGroup), isGroup) {
			sessionExecutor.RegisterSession(tool)
		}
	}
	// 注册 skill 管理工具（skill_list / skill_install / skill_remove）：让 AI
	// 无需后台面板即可自行安装/卸载技能（配置门控，默认关闭）
	if p.cfg.SkillTool.Enable {
		for _, tool := range newSkillTools(p) {
			sessionExecutor.RegisterSession(tool)
		}
	}
	// 注册 MCP 管理工具（mcp_list / mcp_add / mcp_remove / mcp_reconnect）：让 AI
	// 自行管理 MCP 服务器，配置写入 files.mcp_json 持久化并即时热注册生效
	// （配置门控，默认关闭）
	if p.cfg.MCPTool.Enable {
		for _, tool := range newMCPTools(p) {
			sessionExecutor.RegisterSession(tool)
		}
	}
}

// mainMaxIterations 主对话（及子代理/定时任务/试聊室）的工具调用轮数上限：
// 0 表示不限制（由 aichat 编排层的重复调用/无进展看门狗兜底）；负数归一为 0。
func (p *AIChatPlugin) mainMaxIterations() int {
	if p.cfg.MaxIterations <= 0 {
		return 0
	}
	return p.cfg.MaxIterations
}

// llmClientOptions 与会话无关的全局请求（备用识图 / 向量化）客户端可选参数：
// 自定义请求头中的会话占位符按 global 渲染。
func (p *AIChatPlugin) llmClientOptions() []aichat.LLMClientOption {
	return p.llmClientOptionsWith(headerVarsGlobal, nil)
}

// llmClientOptionsFor 会话级请求的客户端可选参数：自定义请求头中的会话占位符
// 按该会话渲染，并附加动态请求头提供者——每次请求重新取值，新建会话后
// （token 换新）自动生效，无需重建客户端。配置里没有会话占位符时直接按静态
// 头下发，不生成会话 token。
func (p *AIChatPlugin) llmClientOptionsFor(scope headerScope) []aichat.LLMClientOption {
	if !headersNeedSession(p.customHeaders) {
		return p.llmClientOptionsWith(headerVarsGlobal, nil)
	}
	return p.llmClientOptionsWith(p.headerVarsFor(scope), p.headerProviderFor(scope))
}

// llmClientOptionsWith 组装公共可选参数：重试、prompt 缓存、自定义请求头、
// 备用模型。vars 为构造时的静态头取值；provider 非空时每次请求按它重新渲染
// 自定义头（覆盖静态层）。供主对话 / 子代理 / 定时任务 / 压缩器 / OCR 的
// 所有客户端统一使用。
func (p *AIChatPlugin) llmClientOptionsWith(vars headerVars, provider func() map[string]string) []aichat.LLMClientOption {
	var opts []aichat.LLMClientOption
	if p.cfg.Retry.MaxAttempts > 1 {
		baseDelay := time.Duration(p.cfg.Retry.BaseDelaySec) * time.Second
		if baseDelay <= 0 {
			baseDelay = 2 * time.Second
		}
		opts = append(opts, aichat.WithRetry(p.cfg.Retry.MaxAttempts, baseDelay))
	}
	// Prompt 缓存：仅 anthropic 格式生效（cache_control 断点），
	// chat_completions / responses 为自动前缀缓存，无需配置
	opts = append(opts, aichat.WithPromptCache(aichat.PromptCacheConfig{
		Enable: p.cfg.PromptCache.Enable,
		TTL:    p.cfg.PromptCache.TTL,
	}))
	// 自定义请求头：主模型与备用模型的后端客户端都会附加（WithHeaders 在
	// 备用客户端构造时透传），空配置不影响原有行为；会话级请求的占位符
	// 每请求重新渲染（如 ${session} 在 #新对话 后换新）
	if len(p.customHeaders) > 0 {
		opts = append(opts, aichat.WithHeaders(renderHeaders(p.customHeaders, vars)))
		if provider != nil {
			opts = append(opts, aichat.WithHeaderProvider(provider))
		}
	}
	if p.cfg.Fallback.Model != "" {
		opts = append(opts, aichat.WithFallback(p.cfg.Fallback.BaseURL, p.cfg.Fallback.APIKey, p.cfg.Fallback.Model, p.cfg.Fallback.APIFormat))
	}
	// 单次 LLM 请求保护（替代原「回合 5 分钟硬超时」作为上游挂死的兜底）：
	// 请求总超时 + 流式空闲超时；0 表示不限制。
	if p.cfg.LLMGuard.RequestTimeoutSec > 0 {
		opts = append(opts, aichat.WithRequestTimeout(secondsDuration(p.cfg.LLMGuard.RequestTimeoutSec)))
	}
	if p.cfg.LLMGuard.StreamIdleTimeoutSec > 0 {
		opts = append(opts, aichat.WithStreamIdleTimeout(secondsDuration(p.cfg.LLMGuard.StreamIdleTimeoutSec)))
	}
	return opts
}

// subagentLLMConfig 子代理（含 Agent 团队成员、AI 定时任务）模型配置：跟随主模型。
func (p *AIChatPlugin) subagentLLMConfig() (baseURL, apiKey, model, format string) {
	return p.cfg.BaseURL, p.cfg.APIKey, p.cfg.Model, p.cfg.APIFormat
}

// compressorLLMConfig 压缩器模型配置：留空字段回退主模型配置。
func (p *AIChatPlugin) compressorLLMConfig() (baseURL, apiKey, model, format string) {
	baseURL, apiKey, model, format = p.cfg.BaseURL, p.cfg.APIKey, p.cfg.Model, p.cfg.APIFormat
	if p.cfg.Compressor.BaseURL != "" {
		baseURL = p.cfg.Compressor.BaseURL
	}
	if p.cfg.Compressor.APIKey != "" {
		apiKey = p.cfg.Compressor.APIKey
	}
	if p.cfg.Compressor.Model != "" {
		model = p.cfg.Compressor.Model
	}
	if p.cfg.Compressor.APIFormat != "" {
		format = p.cfg.Compressor.APIFormat
	}
	return baseURL, apiKey, model, format
}

// buildCompressorClient 构造上下文压缩专用 LLM 客户端；配置三字段全空时
// 返回 nil（压缩复用主对话客户端）。构造失败仅记日志并返回 nil 降级。
// scope 用于渲染该会话的请求头占位符（与主客户端一致）。
func (p *AIChatPlugin) buildCompressorClient(scope headerScope) *aichat.LLMClient {
	if p.cfg.Compressor.BaseURL == "" && p.cfg.Compressor.APIKey == "" && p.cfg.Compressor.Model == "" {
		return nil
	}
	baseURL, apiKey, model, format := p.compressorLLMConfig()
	client, err := aichat.NewLLMClient(baseURL, apiKey, model,
		append(p.llmClientOptionsFor(scope), aichat.WithAPIFormat(format))...)
	if err != nil {
		p.Logger.Error("创建压缩器 LLM 客户端失败，压缩将复用主对话模型", "error", err.Error())
		return nil
	}
	return client
}

func (p *AIChatPlugin) getChat(b bot.Bot, id message.QID, isGroup bool, prompt string) (*aichat.ChatBot, error) {
	key := sessionKey(id, isGroup)
	if v, ok := p.chats.Load(key); ok {
		e := v.(*chatEntry)
		e.lastActive.Store(time.Now().Unix())
		p.sessionBots.Store(key, b) // 供后台兜底清扫器复用
		// Prompt 覆盖热生效：面板修改 files.prompt_json 后，驻留会话在下一轮
		// 对话时同步新的系统提示词（覆盖词 + 场景描述），无需重启或等会话回收
		if e.prompt != prompt {
			e.prompt = prompt
			e.chat.SetSystemPrompt(prompt)
			e.chat.SetScenePrompt(p.buildGuidePrompt(p.mainGuideOptions(b, isGroup)) + p.buildScenePrompt(b, id, isGroup))
		}
		return e.chat, nil
	}
	// 会话未驻留（首次发言或被淘汰后）：重新创建并从持久层回放历史
	{
		// 每个会话创建独立的 SessionToolExecutor，动态加载的工具互不影响
		sessionExecutor := p.toolExecutor.NewSessionExecutor()
		p.registerScopedTools(sessionExecutor, id, isGroup)
		// 注入事件来源平台的专属工具（如 QQ 的 AI 语音/戳一戳/群签到；
		// 适配器外观实现 aitool.Provider 时生效，见 platformtools.go）
		p.registerPlatformTools(sessionExecutor, b, id, isGroup)
		// 注册任务清单工具（仅主会话；子代理/定时任务的一次性会话不共享父会话清单）
		if p.cfg.Todo.Enable && p.todoManager != nil {
			sessionExecutor.RegisterSession(newTodoWriteTool(p.todoManager, key))
		}
		// 注册中途主动发消息工具（仅主会话）：回合执行到一半时把进度/中间结论
		// 直接发给用户，发送后继续执行、回合结束时仍给最终回复
		sessionExecutor.RegisterSession(newSendMessageTool())
		// 注册子代理委派工具（仅主会话；子代理的一次性会话不注册，防止递归委派）。
		// subagent.enable=false 时不注册，主 AI 也就无法委派。
		if p.cfg.Subagent.Enable {
			for _, tool := range newSubagentTools(p, b, id, isGroup) {
				sessionExecutor.RegisterSession(tool)
			}
			// 交接工具：把剩余工作交后台（优雅收口的落点）
			for _, tool := range newHandoffTools(p, b, id, isGroup) {
				sessionExecutor.RegisterSession(tool)
			}
		}
		// 注册 Agent 团队工具（仅主会话；团队成员的一次性会话经 registerScopedTools
		// 不注册团队工具，防止递归组建团队）
		for _, tool := range newTeamTools(p, b, id, isGroup) {
			sessionExecutor.RegisterSession(tool)
		}
		// 注册长任务目标工具（仅主会话；跨回合续跑由运行器驱动）
		if p.goalStore != nil && p.cfg.Goal.Enable {
			for _, tool := range newGoalTools(p, id, isGroup) {
				sessionExecutor.RegisterSession(tool)
			}
		}
		// 注册后台工作流工具（DAG 多子代理编排；执行同样走子代理引擎）
		if p.cfg.Subagent.Enable {
			for _, tool := range newWorkflowTools(p, b, id, isGroup) {
				sessionExecutor.RegisterSession(tool)
			}
		}
		// 注册团队任务板工具（持久化任务板，复用任务表；团队/子代理按任务协作）
		if p.taskStore != nil {
			for _, tool := range newTeamBoardTools(p, id, isGroup) {
				sessionExecutor.RegisterSession(tool)
			}
		}
		// 场景段（固定指引 + 场景描述）经 WithScenePrompt 注入，组装时排在
		// available_skills 之后，保住「覆盖词 + skills + 固定指引」的跨会话共享
		// 前缀；固定指引在前、每会话不同的场景描述在后（见 buildGuidePrompt）。
		scene := p.buildGuidePrompt(p.mainGuideOptions(b, isGroup)) + p.buildScenePrompt(b, id, isGroup)
		// 每个会话独立的历史持久化存储；g:/f: 前缀避免群聊与好友 id 相同导致历史串扰。
		// 历史行级存储于 ania_chat_session/ania_chat_message（增量追加只插入新行）；
		// historyDB 未就绪（探测/建表失败）时为 nil，历史仅在内存窗口内有效
		var historyStore aichat.HistoryStore
		if p.historyDB != nil {
			historyStore = newSQLHistoryStore(p.historyDB, key, p.Logger)
		}
		scope := sessionHeaderScope(id, isGroup)
		c, err := aichat.NewChatBot(
			p.cfg.BaseURL,
			p.cfg.APIKey,
			p.cfg.Model,
			prompt,
			p.cfg.MaxContextTokens,
			sessionExecutor,
			historyStore,
			aichat.WithClientOptions(append(p.llmClientOptionsFor(scope), aichat.WithAPIFormat(p.cfg.APIFormat))...),
			aichat.WithCompressorClient(p.buildCompressorClient(scope)),
			aichat.WithScenePrompt(scene),
		)
		if err != nil {
			p.Logger.Error("创建 ChatBot 失败", "error", err.Error())
			return nil, err
		}
		c.SetMaxIterations(p.mainMaxIterations())
		// 注入 SkillManager，让 system prompt 包含 available_skills
		if p.skillManager != nil {
			c.SetSkillManager(p.skillManager)
		}
		// 注入钩子执行器：UserPromptSubmit / PreCompact / PostToolUse 埋点生效
		if p.hookManager != nil {
			c.SetHookRunner(p.hookManager, key, agenthook.AgentKindMain)
		}
		// 回放持久化的历史，使对话跨重启延续。
		// 带超时：getChat 在持有会话锁的调用栈内执行，无 deadline 的 DB 读若卡住
		//（锁等待/连接半开）会让该会话被永久占住，后续消息全部入队且无人消费
		//（清扫器同样拿不到锁）——表现为"会话卡死"。超时按空历史继续（load 本身
		// 已有容错：加载失败不阻断对话）。
		loadCtx, cancelLoad := context.WithTimeout(context.Background(), historyLoadTimeout)
		c.LoadHistory(loadCtx)
		cancelLoad()
		p.chats.Store(key, newChatEntry(c, id, isGroup, prompt))
		p.sessionBots.Store(key, b)
		// SessionStart 钩子：会话（重）创建（首次发言或被淘汰后重建）；
		// 产出的上下文暂存，由下一轮对话消费一次（见 processChatBatch）
		if p.hookManager != nil {
			res := p.hookManager.Run(context.Background(), agenthook.EventSessionStart,
				agenthook.Payload{SessionKey: key, AgentKind: agenthook.AgentKindMain})
			if res.Context != "" {
				p.sessionInject.Store(key, res.Context)
			}
		}
		return c, nil
	}
}
