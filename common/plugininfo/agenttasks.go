package plugininfo

// 面板「后台任务」页使用的只读视图类型。
//
// 放在 common/plugininfo 而不是 bot/adminpanel：插件只允许依赖 common/* 与
// bot/component/*，面板接口由 adminpanel 定义、通过类型别名引用这里的结构，
// 插件实现方法时无需 import bot/adminpanel（与 team/querylog 等面板数据源一致）。

// AgentTaskView 后台任务注册表的一行（对应 SQL 表 ania_agent_task，面板展示用）。
// 时间戳统一 unix 秒，0 表示未开始 / 未结束。
//
// 同一个类型承载两种视图：列表只填轻量字段（Prompt / Result / Error / Meta 留空，
// HasError 标记是否存在错误），点击行时再按任务 ID 取完整详情。大文本字段带
// omitempty，列表响应不会为每条记录重复输出空串；Prompt/Result/Meta 可能很长，
// 由面板前端负责折叠与结构化展示。
type AgentTaskView struct {
	ID         string `json:"id"`
	SessionKey string `json:"session_key"`
	ParentID   string `json:"parent_id"`
	Kind       string `json:"kind"`
	Status     string `json:"status"`
	Title      string `json:"title"`
	Prompt     string `json:"prompt,omitempty"`
	Result     string `json:"result,omitempty"`
	Error      string `json:"error,omitempty"`
	HasError   bool   `json:"has_error,omitempty"`
	StopReason string `json:"stop_reason"`
	Meta       string `json:"meta,omitempty"`
	Tokens     int64  `json:"tokens"`
	CreatedAt  int64  `json:"created_at"`
	StartedAt  int64  `json:"started_at"`
	UpdatedAt  int64  `json:"updated_at"`
	FinishedAt int64  `json:"finished_at"`
}

// AgentTaskFilter 后台任务日志导出/清除的筛选条件（零值字段不过滤）。
// 与面板列表的筛选口径一致：Status / Kind 精确匹配，Keyword 不区分大小写匹配
// 标题、任务 ID、会话键与任务指令。注：面板列表在下拉/关键词变化时本地过滤，
// 导出/清除把同样的条件交给后端处理，因此可以覆盖列表未加载的更早记录。
type AgentTaskFilter struct {
	Status  string `json:"status,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Keyword string `json:"keyword,omitempty"`
}

// AgentGoalView 一个 active 会话目标（表 ania_agent_goal，跨回合自动续跑）。
type AgentGoalView struct {
	SessionKey     string `json:"session_key"`
	Objective      string `json:"objective"`
	Phase          string `json:"phase"`
	RoundsStarted  int    `json:"rounds_started"`
	MaxRounds      int    `json:"max_rounds"`
	BlockedCode    string `json:"blocked_code"`
	BlockedMessage string `json:"blocked_message"`
	UpdatedAt      int64  `json:"updated_at"`
}
