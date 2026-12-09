// Package tasklog 提供持久化的执行日志记录能力。
//
// 与控制台日志（log/slog）不同，tasklog 将结构化执行记录落盘到 PersistentStorage，
// 供事后查询与上报（如定时任务的触发 / 成功 / 超时 / 失败记录）。持久化存储固定
// 为 SQL 后端（sqlite/mysql），日志每条一行（ania_task_log 表，过滤条件下推
// WHERE、清除按条件走范围删除）；探测或建表失败时降级为禁用后端（写入静默丢弃），
// 仅记录错误日志。日志 ID 为自增序号的 base36。
//
// 日志不做容量淘汰：一旦写入即长期保留，由管理员在面板手动导出或清除。
package tasklog

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jeanhua/AniaBot/common/storage"
)

// Status 执行状态
type Status string

const (
	StatusRunning     Status = "running"     // 已触发，执行中
	StatusSuccess     Status = "success"     // 执行成功
	StatusTimeout     Status = "timeout"     // 执行超时
	StatusError       Status = "error"       // 执行出错
	StatusInterrupted Status = "interrupted" // 进程重启，执行中断
)

// 字段截断上限（符文数），避免单条日志体积失控
const (
	MaxContentRunes = 500  // 触发时发送给 AI 的内容
	MaxReplyRunes   = 1000 // 最终回复
	MaxArgsRunes    = 500  // 工具调用参数
	MaxResultRunes  = 1000 // 工具执行结果
)

// MaxToolCallRecords 单条日志最多保留的工具调用明细条数。
// 超出部分丢弃，实际总数见 Entry.ToolCallsTotal。
const MaxToolCallRecords = 200

// ToolCallRecord 一次工具调用的执行记录（如 bash 命令的执行详情）
type ToolCallRecord struct {
	Name       string `json:"name"`
	Arguments  string `json:"arguments,omitempty"`
	Result     string `json:"result,omitempty"`
	DurationMs int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

// StatRow 一条日志的统计字段（不含完整 payload 与工具明细），供 Token 统计聚合。
// SQL 后端从冗余统计列读取，避免为了统计反复解析大体积 payload。
type StatRow struct {
	Time             time.Time
	TargetType       string
	TargetID         string
	Status           Status
	Iterations       int
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	CachedTokens     int
}

// Summary 一条执行日志的列表摘要（不含触发内容、工具调用明细与最终回复等
// 大字段）。面板列表只拉取摘要，用户点击某一行时再用 Logger.Get 按 ID 读取
// 完整记录，避免一次传输数十条大文本导致页面加载缓慢。
type Summary struct {
	ID               string    `json:"id"`
	TaskID           string    `json:"task_id"`
	TaskTitle        string    `json:"task_title"`
	TargetType       string    `json:"target_type"`
	TargetID         string    `json:"target_id"`
	TriggerTime      time.Time `json:"trigger_time"`
	Status           Status    `json:"status"`
	DurationMs       int64     `json:"duration_ms"`
	Iterations       int       `json:"iterations,omitempty"`
	ToolCallsTotal   int       `json:"tool_calls_total,omitempty"`
	Error            string    `json:"error,omitempty"` // 列表展示用，已按摘要长度截断（完整内容见详情）
	OutputSkipped    bool      `json:"output_skipped,omitempty"`
	PromptTokens     int       `json:"prompt_tokens,omitempty"`
	CompletionTokens int       `json:"completion_tokens,omitempty"`
	TotalTokens      int       `json:"total_tokens,omitempty"`
	CachedTokens     int       `json:"cached_tokens,omitempty"`
}

// summaryErrorRunes 列表摘要中错误信息（含堆栈）的最大展示字符数，
// 完整错误在详情接口返回。
const summaryErrorRunes = 200

// summarize 把完整日志投影为列表摘要。
func summarize(e Entry) Summary {
	total := e.ToolCallsTotal
	if total == 0 {
		// 升级前的历史记录没有 tool_calls_total，用明细条数兜底
		total = len(e.ToolCalls)
	}
	return Summary{
		ID:               e.ID,
		TaskID:           e.TaskID,
		TaskTitle:        e.TaskTitle,
		TargetType:       e.TargetType,
		TargetID:         e.TargetID,
		TriggerTime:      e.TriggerTime,
		Status:           e.Status,
		DurationMs:       e.DurationMs,
		Iterations:       e.Iterations,
		ToolCallsTotal:   total,
		Error:            Truncate(e.Error, summaryErrorRunes),
		OutputSkipped:    e.OutputSkipped,
		PromptTokens:     e.PromptTokens,
		CompletionTokens: e.CompletionTokens,
		TotalTokens:      e.TotalTokens,
		CachedTokens:     e.CachedTokens,
	}
}

// Entry 一条执行日志
type Entry struct {
	ID               string           `json:"id"` // 日志 ID（自增序号的 base36）
	TaskID           string           `json:"task_id"`
	TaskTitle        string           `json:"task_title"`
	TargetType       string           `json:"target_type"` // group / friend
	TargetID         string           `json:"target_id"`
	TriggerTime      time.Time        `json:"trigger_time"`
	TriggerContent   string           `json:"trigger_content,omitempty"` // 触发时发送给 AI 的内容（截断）
	Status           Status           `json:"status"`
	DurationMs       int64            `json:"duration_ms"`
	Iterations       int              `json:"iterations,omitempty"` // LLM 调用轮数
	ToolCalls        []ToolCallRecord `json:"tool_calls,omitempty"`
	ToolCallsTotal   int              `json:"tool_calls_total,omitempty"` // 工具调用总数（明细被截断时大于 len(ToolCalls)）
	Error            string           `json:"error,omitempty"`
	Reply            string           `json:"reply,omitempty"`          // 最终回复（截断）
	OutputSkipped    bool             `json:"output_skipped,omitempty"` // AI 调用 skip_output：本轮最终回复未发送给目标
	SkipReason       string           `json:"skip_reason,omitempty"`    // 跳过输出时 AI 说明的原因
	PromptTokens     int              `json:"prompt_tokens,omitempty"`
	CompletionTokens int              `json:"completion_tokens,omitempty"`
	TotalTokens      int              `json:"total_tokens,omitempty"`
	CachedTokens     int              `json:"cached_tokens,omitempty"` // 命中上游 prompt 缓存的 token 数（提供方支持时才有）
	FinishedAt       time.Time        `json:"finished_at"`
}

// Truncate 按符文数截断字符串，超出时追加省略标记。max<=0 时不截断。
func Truncate(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max]) + "…"
}

// backend 日志存储后端。调用方（Logger）持有 mu 并保证写路径串行，
// 后端实现无需额外加锁。错误内部记录日志（后端持有 logger）。
type backend interface {
	// maxSeq 返回已分配的最大序号（启动初始化计数器用）；无记录时返回 0。
	maxSeq() uint64
	// insert 追加一条日志。
	insert(seq uint64, e Entry)
	// load 按序号读取一条日志（Update 定位用）。
	load(seq uint64) (Entry, bool)
	// overwrite 按序号覆盖一条日志（Update 落盘用）。
	overwrite(seq uint64, e Entry)
	// clear 清除满足条件的日志（零值条件清除全部），返回删除条数。
	clear(f Filter) int
	// stats 返回满足条件的轻量统计行（不含完整 payload），供 Token 统计聚合。
	stats(f Filter) []StatRow
	// recent 返回最近 limit 条日志（新在前）；limit<=0 时返回全部。
	recent(limit int) []Entry
	// query 按条件过滤日志（新在前），beforeSeq>0 时仅返回序号更小的记录，
	// 最多 limit 条（limit<=0 不限）。f.match 为最终判定。
	query(f Filter, beforeSeq uint64, limit int) []Entry
	// markRunningInterrupted 把所有 running 状态日志标记为 interrupted
	//（进程重启后无法正常收尾的遗留执行），返回更新条数。
	markRunningInterrupted(now time.Time) int
}

// Logger 持久化执行日志记录器。
//
// 内部用互斥串行化 Record/Update；读取（Recent 等）每次直接从存储加载
// 最新快照，不持有内存缓存，保证与落盘状态一致。日志 ID 为自增序号的 base36。
type Logger struct {
	backend backend
	logger  *slog.Logger
	mu      sync.Mutex
	seq     uint64
}

// New 创建日志记录器。持久化存储固定为 SQL 后端（sqlite/mysql），日志走
// ania_task_log 行级存储；探测或建表失败时降级为禁用后端（写入静默丢弃、
// 读取返回空），仅记录错误日志。日志不做容量淘汰，全部保留。
func New(store storage.PersistentStorage, logger *slog.Logger) *Logger {
	l := &Logger{logger: logger}
	if l.logger == nil {
		l.logger = slog.Default()
	}
	db, dialect, ok := storage.SQLBackend(store)
	if !ok {
		l.logger.Error("持久化存储不支持 SQL，任务日志禁用")
		l.backend = disabledBackend{}
		return l
	}
	if err := storage.EnsureTables(context.Background(), db, dialect, taskLogTables...); err != nil {
		l.logger.Error("创建任务日志表失败，任务日志禁用", "error", err.Error())
		l.backend = disabledBackend{}
		return l
	}
	// Token 统计依赖冗余统计列，旧库按需补列并回填一次
	hasStats, statsAdded := ensureStatsColumns(context.Background(), db, dialect, l.logger)
	be := newSQLBackend(db, l.logger, hasStats, dialect)
	if statsAdded {
		be.backfillStats()
	}
	l.backend = be
	l.seq = l.backend.maxSeq()
	return l
}

// disabledBackend SQL 探测/建表失败时的占位后端：写入静默丢弃、读取返回空。
type disabledBackend struct{}

func (disabledBackend) maxSeq() uint64                       { return 0 }
func (disabledBackend) insert(uint64, Entry)                 {}
func (disabledBackend) load(uint64) (Entry, bool)            { return Entry{}, false }
func (disabledBackend) overwrite(uint64, Entry)              {}
func (disabledBackend) clear(Filter) int                     { return 0 }
func (disabledBackend) stats(Filter) []StatRow               { return nil }
func (disabledBackend) recent(int) []Entry                   { return nil }
func (disabledBackend) query(Filter, uint64, int) []Entry    { return nil }
func (disabledBackend) markRunningInterrupted(time.Time) int { return 0 }

// Record 追加一条日志并落盘，返回写入的 Entry（含分配的 ID）。
func (l *Logger) Record(e Entry) Entry {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.seq++
	e.ID = strconv.FormatUint(l.seq, 36)
	if e.TriggerTime.IsZero() {
		e.TriggerTime = time.Now()
	}
	if e.FinishedAt.IsZero() && e.Status != StatusRunning {
		e.FinishedAt = time.Now()
	}

	l.backend.insert(l.seq, e)
	return e
}

// Update 按日志 ID 更新一条已存在的记录（如 running → success）。未找到时忽略。
func (l *Logger) Update(id string, mutate func(*Entry)) {
	if id == "" {
		return
	}
	// ID 即序号的 base36，直接定位记录，无需全量扫描
	n, err := strconv.ParseUint(id, 36, 64)
	if err != nil || n == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	e, ok := l.backend.load(n)
	if !ok {
		return
	}
	mutate(&e)
	l.backend.overwrite(n, e)
}

// MarkRunningInterrupted 将遗留的 running 状态日志统一标记为 interrupted
// （进程重启导致执行中断，未能正常收尾）。返回更新条数。
func (l *Logger) MarkRunningInterrupted() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.backend.markRunningInterrupted(time.Now())
}

// interruptEntry 把一条 running 日志回填为中断状态：状态、中断时间与说明，
// 并补记耗时（从触发到重启时刻）。
func interruptEntry(e *Entry, now time.Time) {
	e.Status = StatusInterrupted
	e.Error = "进程重启，执行中断"
	e.FinishedAt = now
	if !e.TriggerTime.IsZero() {
		e.DurationMs = now.Sub(e.TriggerTime).Milliseconds()
	}
}

// Recent 返回最近 limit 条日志（新在前）。limit<=0 时返回全部。
func (l *Logger) Recent(limit int) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.backend.recent(limit)
}

// RecentForTask 返回指定任务的最近 limit 条日志（新在前）。limit<=0 时返回全部。
func (l *Logger) RecentForTask(taskID string, limit int) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.backend.query(Filter{TaskID: taskID}, 0, limit)
}

// RecentForTarget 返回指定触发对象的最近 limit 条日志（新在前）。limit<=0 时返回全部。
// 供会话视角查询使用：AI 工具与 /clock 命令按当前会话过滤，不暴露其他会话的任务日志。
func (l *Logger) RecentForTarget(targetType, targetID string, limit int) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.backend.query(Filter{TargetType: targetType, TargetID: targetID}, 0, limit)
}

// Filter 执行日志的查询条件，零值字段不参与过滤。
type Filter struct {
	TargetType string    // group / friend
	TargetID   string    // 目标会话 ID / 用户 ID（精确匹配）
	TaskID     string    // 任务 ID（精确匹配）
	Status     Status    // 执行状态（精确匹配）
	Start      time.Time // 触发起始时间（含），零值不限
	End        time.Time // 触发截止时间（含），零值不限
	Keyword    string    // 任务标题包含的关键词（不区分大小写）
	Before     string    // 分页游标：仅返回比该日志 ID 更旧的记录（空为从最新开始）
	Limit      int       // 返回条数上限，<=0 时取默认值
}

// match 判断一条日志是否满足过滤条件。
func (f Filter) match(e Entry) bool {
	if f.TargetType != "" && e.TargetType != f.TargetType {
		return false
	}
	if f.TargetID != "" && e.TargetID != f.TargetID {
		return false
	}
	if f.TaskID != "" && e.TaskID != f.TaskID {
		return false
	}
	if f.Status != "" && e.Status != f.Status {
		return false
	}
	if !f.Start.IsZero() && e.TriggerTime.Before(f.Start) {
		return false
	}
	if !f.End.IsZero() && e.TriggerTime.After(f.End) {
		return false
	}
	if f.Keyword != "" && !strings.Contains(strings.ToLower(e.TaskTitle), strings.ToLower(f.Keyword)) {
		return false
	}
	return true
}

// Query 按条件过滤日志（新在前），最多返回 f.Limit 条（<=0 返回全部）。
// f.Before 非空时作为分页游标，仅返回比它更旧的记录。
func (l *Logger) Query(f Filter) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.backend.query(f, parseBeforeSeq(f.Before), f.Limit)
}

// QuerySummaries 按条件返回日志摘要（新在前），分页语义与 Query 一致。
// 摘要不含触发内容、工具调用明细与最终回复，供面板列表使用；详情用 Get 读取。
func (l *Logger) QuerySummaries(f Filter) []Summary {
	l.mu.Lock()
	defer l.mu.Unlock()
	entries := l.backend.query(f, parseBeforeSeq(f.Before), f.Limit)
	if len(entries) == 0 {
		return nil
	}
	out := make([]Summary, 0, len(entries))
	for _, e := range entries {
		out = append(out, summarize(e))
	}
	return out
}

// Get 按日志 ID 返回一条完整记录；不存在时 ok=false。
func (l *Logger) Get(id string) (Entry, bool) {
	if id == "" {
		return Entry{}, false
	}
	// ID 即序号的 base36，直接定位记录，无需全量扫描
	n, err := strconv.ParseUint(id, 36, 64)
	if err != nil || n == 0 {
		return Entry{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.backend.load(n)
}

// Clear 清除满足条件的日志（零值条件清除全部），返回删除条数。
func (l *Logger) Clear(f Filter) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.backend.clear(f)
}

// Stats 返回满足条件的轻量统计行（按时间升序，不含完整 payload），
// 供 Token 统计按全部留存日志聚合。f.Before/Limit 不参与统计。
func (l *Logger) Stats(f Filter) []StatRow {
	f.Before, f.Limit = "", 0
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.backend.stats(f)
}

// parseBeforeSeq 把分页游标（日志 ID，序号的 base36）解析为序号；非法时为 0（不生效）。
func parseBeforeSeq(before string) uint64 {
	if before == "" {
		return 0
	}
	n, err := strconv.ParseUint(before, 36, 64)
	if err != nil {
		return 0
	}
	return n
}
