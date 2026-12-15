// Package adminpanel 提供 AniaBot 的 Web 控制面板。
//
// 面板由后端 API（纯 net/http，零额外依赖）与内嵌的 Vue SPA（go:embed dist）
// 组成，功能包括：配置管理（读取/修改配置中心，重启后生效）、运行状态总览、
// 插件列表、群/好友列表与 AI 定时任务管理（列表 / 启停）与执行日志、
// 操作日志（面板与 AI 工具的管理操作审计，见 component/oplog）。
//
// 认证：首次启动生成随机初始密码打印到控制台，SHA-256+salt 哈希存于持久化
// 存储的 __admin 命名空间；登录后签发内存会话（HttpOnly Cookie，24h 过期）。
// 登录接口带防爆破：按来源 IP 统计失败次数，超限锁定并固定延迟响应（见 loginguard.go）。
//
// 注意：使用独立的 http.ServeMux，绝不注册到 http.DefaultServeMux
// （NapCat HTTP 适配器占用了默认 mux 的 / 路由）。
package adminpanel

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jeanhua/AniaBot/bot/component/consollog"
	"github.com/jeanhua/AniaBot/bot/component/msglog"
	"github.com/jeanhua/AniaBot/bot/component/oplog"
	"github.com/jeanhua/AniaBot/bot/component/querylog"
	"github.com/jeanhua/AniaBot/bot/component/sysrestart"
	"github.com/jeanhua/AniaBot/bot/component/tasklog"
	"github.com/jeanhua/AniaBot/bot/core/configstore"
	"github.com/jeanhua/AniaBot/bot/marketplace"
	"github.com/jeanhua/AniaBot/common/adapter"
	"github.com/jeanhua/AniaBot/common/pluginconfig"
	"github.com/jeanhua/AniaBot/common/plugininfo"
	"github.com/jeanhua/AniaBot/common/storage"
)

//go:embed dist
var distFS embed.FS

// BotInfo 面板需要的 Bot 运行信息（由 *core.AniaBot 实现，避免 import 环）。
// 群/好友列表属平台适配器专属能力，不在此接口，经 Options.Contacts 提供。
type BotInfo interface {
	GetPluginList() []plugininfo.PluginInfo
	GoroutineNum() int32
	StartTime() time.Time
}

// AdapterStatus 单个平台适配器的连接状态（面板状态总览展示）。
type AdapterStatus struct {
	Name     string `json:"name"`
	Platform string `json:"platform"`
	State    string `json:"state"`
	Detail   string `json:"detail"`
}

// ContactSource 单个适配器的通讯录（群/好友列表）能力来源。
// 仅收集了实现 adapter.ContactsExt 的适配器；Telegram、QQ 官方等无枚举 API
// 的平台不会出现在列表中。
type ContactSource struct {
	Name     string              // 适配器名（如 napcat、feishu）
	Platform string              // 平台标识（如 qq、feishu）
	Contacts adapter.ContactsExt // 通讯录能力
}

// TaskLogSource 可选接口：插件实现后，面板「任务日志」页可按条件查询其定时任务
// 执行日志，并支持导出与清除（当前由 AI 对话插件的 clock 功能实现）。
type TaskLogSource interface {
	TaskLogQuery(f tasklog.Filter) []tasklog.Entry
	// TaskLogStats 返回轻量统计行（全量留存记录），供 Token 统计聚合
	TaskLogStats(f tasklog.Filter) []tasklog.StatRow
	// TaskLogClear 清除满足条件的执行日志（零值条件清除全部），返回删除条数
	TaskLogClear(f tasklog.Filter) int
}

// TaskLogSummarySource 可选接口：在 TaskLogSource 之外提供轻量列表投影。
// 执行日志的触发内容 / 工具调用明细 / 最终回复可能很大，面板默认只拉取摘要，
// 点击某一行时再通过 TaskLogDetailSource 按 ID 读取完整记录。
type TaskLogSummarySource interface {
	// TaskLogSummaries 返回满足条件的日志摘要（新在前，分页语义与 TaskLogQuery 一致）
	TaskLogSummaries(f tasklog.Filter) []tasklog.Summary
}

// TaskLogDetailSource 可选接口：在 TaskLogSource 之外按日志 ID 返回完整记录，
// 供面板点击列表行时按需加载详情。
type TaskLogDetailSource interface {
	// TaskLogDetail 返回指定日志的完整记录；不存在（含已被清除）时 ok=false
	TaskLogDetail(id string) (tasklog.Entry, bool)
}

// ClockTaskSource 可选接口：插件实现后，面板可对其定时任务做增删改查与启停
// （当前由 AI 对话插件的 clock 功能实现）。
type ClockTaskSource interface {
	ClockTasks() []plugininfo.ClockTaskInfo
	CreateClockTask(t plugininfo.ClockTaskCreate) (string, error)
	UpdateClockTask(id string, f plugininfo.ClockTaskUpdate) error
	DeleteClockTask(id string) error
}

// MsgLogSource 可选接口：插件实现后，面板「消息日志」页可展示其记录的
// 群消息 / 好友消息 / 通知事件（当前由日志打印插件实现）。
// beforeID>0 时仅返回 ID 小于它的更旧日志（滚动分页游标）。
type MsgLogSource interface {
	MsgLogPage(limit int, beforeID uint64) []msglog.Entry
}

// MsgLogSessionSource 可选接口：在 MsgLogSource 之外提供聊天式面板所需的
// 「按会话」能力（当前由日志打印插件实现）。
// 未实现时面板退化为单一流水视图，原有分页功能不受影响。
type MsgLogSessionSource interface {
	// MsgLogSessions 返回会话摘要列表（按最近活动倒序）
	MsgLogSessions() []msglog.Session
	// MsgLogSessionPage 返回指定会话的一页日志（新在前）：
	// beforeID>0 仅返回更旧日志；afterID>0 仅返回更新的日志（轮询增量）
	MsgLogSessionPage(session string, limit int, beforeID, afterID uint64) []msglog.Entry
}

// MsgLogMediaSource 可选接口：为消息日志里的过期媒体地址续期。
// QQ 等平台的图片 / 文件地址带 rkey 等时效性鉴权参数，过期后浏览器访问
// 只会拿到 4xx；面板媒体代理在转发失败时调用本接口向平台重新申请地址。
// 未实现时媒体加载失败直接报错（与旧版行为一致）。
type MsgLogMediaSource interface {
	// MsgLogMediaURL 重新解析 entryID 对应日志里第 index 个媒体的可访问地址
	// （index 为 Entry.Media 下标）。取不到可用地址时返回 false。
	MsgLogMediaURL(entryID uint64, index int) (string, bool)
}

// MsgLogDeleteSource 可选接口：面板可删除消息日志（「消息日志」页右键删除）。
// 删除只影响面板留存的记录，不会撤回平台上的原消息。
// 未实现时面板的删除入口不可用（接口返回 404）。
type MsgLogDeleteSource interface {
	// MsgLogDelete 删除一条日志，返回是否实际删除
	// （日志不存在 / 已被容量淘汰 / 已删除时返回 false）。
	MsgLogDelete(id uint64) bool
}

// MsgLogSessionDeleteSource 可选接口：面板可删除某个会话（群聊 / 私聊 / 系统
// 通知）的全部日志记录（「消息日志」页右键会话「删除会话记录」）。
// 未实现时该入口不可用（接口返回 404）。
type MsgLogSessionDeleteSource interface {
	// MsgLogDeleteSession 删除会话 session 的全部日志，返回删除条数
	// （会话不存在或已无记录时返回 0）。
	MsgLogDeleteSession(session string) int
}

// SkillSource 可选接口：插件实现后，面板可对其 AI skill 做列表 / 上传 / 删除
// （当前由 AI 对话插件实现）。上传/删除后插件负责热重载 skill 注册表。
// 内置 skill 由插件侧拒绝删除，面板按 SkillInfo.Builtin 隐藏删除入口。
type SkillSource interface {
	// SkillList 返回当前 skill 列表（含内置与已禁用）、skills 目录与白名单（空表示加载全部）
	SkillList() (skills []plugininfo.SkillInfo, dir string, whitelist []string)
	// SkillDelete 按名称删除 skill（同时从磁盘移除）并热重载；内置 skill 不可删除
	SkillDelete(name string) error
	// SkillUpload 从 zip 压缩包内容安装 skill 并热重载，filename 为原始文件名
	SkillUpload(filename string, data []byte) error
}

// SkillToggleSource 可选接口：启用/禁用外置 skill（内置 skill 不可禁用）。
// 禁用后 skill 描述不进入上下文、不可被 skill_read 读取；改动即时生效并持久化。
type SkillToggleSource interface {
	SkillSetEnabled(name string, enabled bool) error
}

// SkillDetailSource 可选接口：在 SkillSource 之外提供 SKILL 详情查看能力。
// 插件未实现时，面板详情入口会返回「功能未启用」，不影响列表 / 上传 / 删除。
type SkillDetailSource interface {
	SkillDetail(name string) (plugininfo.SkillDetail, error)
}

// MemorySource 可选接口：插件实现后，面板「记忆管理」页可对其 AI 长期记忆
// 做列表 / 新增 / 编辑 / 删除（当前由 AI 对话插件实现）。改动即时生效，无需重启。
type MemorySource interface {
	// MemoryScopes 返回已有记忆的会话 scope 列表及各自条数
	MemoryScopes() []plugininfo.MemoryScopeInfo
	// MemoryList 返回指定 scope 的全部记忆（新在前）
	MemoryList(scope string) ([]plugininfo.MemoryEntryInfo, error)
	// MemoryCreate 新增一条记忆，返回生成的 ID
	MemoryCreate(up plugininfo.MemoryEntryUpsert) (string, error)
	// MemoryUpdate 按 ID 更新一条记忆
	MemoryUpdate(up plugininfo.MemoryEntryUpsert) error
	// MemoryDelete 按 ID 删除一条记忆
	MemoryDelete(scope, id string) error
}

// MemoryBatchDeleteSource 可选接口：在 MemorySource 之外提供多选批量删除能力。
// 插件未实现时面板逐条调用 MemoryDelete 回退，功能仍可用（只是多几次写入）。
type MemoryBatchDeleteSource interface {
	// MemoryDeleteMany 删除指定 scope 下的多条记忆，返回实际删除条数
	MemoryDeleteMany(scope string, ids []string) (int, error)
}

// QuotaSource 可选接口：插件实现后，面板「配额管理」页可查看每日 Token 用量
// 并清零（当前由 AI 对话插件实现）。改动即时生效，无需重启。
type QuotaSource interface {
	// QuotaSummary 返回当日配额汇总（全局 + 各会话明细）
	QuotaSummary() (plugininfo.QuotaSummaryInfo, error)
	// QuotaReset 清零配额计数：scope 为 "all" 清空当日全部，否则仅清除指定会话（g:/f: 前缀）
	QuotaReset(scope string) error
}

// TeamSource 可选接口：插件实现后，面板「Agent 团队」页可对其自定义团队
// 做列表 / 新增 / 编辑 / 删除（当前由 AI 对话插件实现）。改动即时生效，无需重启。
type TeamSource interface {
	// TeamRoles 返回预置团队成员角色列表（供面板选择器展示）
	TeamRoles() []plugininfo.TeamRoleInfo
	// TeamScopes 返回已有团队的会话 scope 列表及各自数量
	TeamScopes() []plugininfo.TeamScopeInfo
	// TeamList 返回指定 scope 的全部团队
	TeamList(scope string) ([]plugininfo.TeamInfo, error)
	// TeamCreate 新增一个团队
	TeamCreate(up plugininfo.TeamUpsert) error
	// TeamUpdate 替换一个团队的说明与成员
	TeamUpdate(up plugininfo.TeamUpsert) error
	// TeamDelete 删除一个团队
	TeamDelete(scope, name string) error
}

// QueryLogSource 可选接口：插件实现后，面板「Query 日志」页可展示每次 AI 回复
// 的完整执行记录（耗时、token 用量、工具调用详情），并支持导出与清除
// （当前由 AI 对话插件实现）。
type QueryLogSource interface {
	QueryLogRecent(f querylog.Filter) []querylog.Entry
	// QueryLogStats 返回轻量统计行（全量留存记录），供 Token 统计聚合
	QueryLogStats(f querylog.Filter) []querylog.StatRow
	// QueryLogClear 清除满足条件的 Query 日志（零值条件清除全部），返回删除条数
	QueryLogClear(f querylog.Filter) int
}

// QueryLogSummarySource 可选接口：在 QueryLogSource 之外提供轻量列表投影。
// 工具调用结果与最终回复可能达数 MB，面板默认只拉取摘要，点击某一行时再通过
// QueryLogDetailSource 按 ID 读取完整记录。
type QueryLogSummarySource interface {
	// QueryLogSummaries 返回满足条件的日志摘要（新在前，分页语义与 QueryLogRecent 一致）
	QueryLogSummaries(f querylog.Filter) []querylog.Summary
}

// QueryLogDetailSource 可选接口：在 QueryLogSource 之外按日志 ID 返回完整记录，
// 供面板点击列表行时按需加载详情。
type QueryLogDetailSource interface {
	// QueryLogDetail 返回指定日志的完整记录；不存在（含已被清除）时 ok=false
	QueryLogDetail(id string) (querylog.Entry, bool)
}

// KnowledgeBaseSource 可选接口：插件实现后，面板「知识库」页可对其知识库文档
// 做列表 / 新增 / 编辑 / 删除（当前由 AI 对话插件实现）。改动即时生效，无需重启。
type KnowledgeBaseSource interface {
	// KnowledgeScopes 返回已有知识库的作用域列表及各自文档条数
	KnowledgeScopes() []plugininfo.KnowledgeScopeInfo
	// KnowledgeList 返回指定 scope 的全部文档（新在前）
	KnowledgeList(scope string) ([]plugininfo.KnowledgeDocInfo, error)
	// KnowledgeCreate 新增一条文档，返回生成的 ID
	KnowledgeCreate(up plugininfo.KnowledgeDocUpsert) (string, error)
	// KnowledgeUpdate 按 ID 更新一条文档
	KnowledgeUpdate(up plugininfo.KnowledgeDocUpsert) error
	// KnowledgeDelete 按 ID 删除一条文档
	KnowledgeDelete(scope, id string) error
}

// KnowledgeBatchDeleteSource 可选接口：在 KnowledgeBaseSource 之外提供多选批量
// 删除能力。插件未实现时面板逐条调用 KnowledgeDelete 回退，功能仍可用。
type KnowledgeBatchDeleteSource interface {
	// KnowledgeDeleteMany 删除指定 scope 下的多篇文档，返回实际删除条数
	KnowledgeDeleteMany(scope string, ids []string) (int, error)
}

// Options 面板依赖。
type Options struct {
	Listen              string                                                                   // 监听地址，如 127.0.0.1:7700
	Config              *configstore.Store                                                       // 配置中心
	Persistent          storage.PersistentStorage                                                // 根持久化存储（__admin 命名空间存密码哈希）
	Bot                 BotInfo                                                                  // 运行信息来源
	Contacts            []ContactSource                                                          // 各平台通讯录（群/好友列表）能力来源，可为空
	Adapter             func() string                                                            // 适配器连接状态描述
	AdapterDetail       func() string                                                            // 适配器状态详情（最近错误/重试次数，可为 nil）
	AdapterStatuses     func() []AdapterStatus                                                   // 各平台适配器状态列表（可为 nil）
	TaskLogs            func(f tasklog.Filter) []tasklog.Entry                                   // AI 定时任务执行日志（可为 nil）
	TaskLogSummaries    func(f tasklog.Filter) []tasklog.Summary                                 // 定时任务日志的轻量列表投影（可为 nil）
	TaskLogDetail       func(id string) (tasklog.Entry, bool)                                    // 单条定时任务日志的完整详情（可为 nil）
	TaskLogsStats       func(f tasklog.Filter) []tasklog.StatRow                                 // 定时任务日志的轻量统计行（可为 nil）
	TaskLogsClear       func(f tasklog.Filter) int                                               // 清除定时任务执行日志（可为 nil）
	Clocks              ClockTaskSource                                                          // AI 定时任务列表与启停（可为 nil）
	MsgLogs             func(limit int, beforeID uint64) []msglog.Entry                          // 消息日志（群/好友/通知，可为 nil）
	MsgLogSessions      func() []msglog.Session                                                  // 消息日志的会话摘要（可为 nil）
	MsgLogSessionPage   func(session string, limit int, beforeID, afterID uint64) []msglog.Entry // 按会话分页（可为 nil）
	MsgLogMedia         func(entryID uint64, index int) (string, bool)                           // 媒体地址续期（可为 nil）
	MsgLogDelete        func(id uint64) bool                                                     // 删除单条消息日志（可为 nil）
	MsgLogDeleteSession func(session string) int                                                 // 删除整个会话的消息日志（可为 nil）
	Skills              SkillSource                                                              // AI skill 管理（可为 nil）
	Memories            MemorySource                                                             // AI 长期记忆管理（可为 nil）
	Knowledge           KnowledgeBaseSource                                                      // AI 知识库管理（可为 nil）
	Teams               TeamSource                                                               // Agent 团队管理（可为 nil）
	Quota               QuotaSource                                                              // 每日 Token 配额管理（可为 nil）
	ChatConsole         ChatConsoleSource                                                        // 面板试聊室（面板内直接与 AI 对话测试，可为 nil）
	Contexts            ContextSource                                                            // 会话上下文管理（查看/清空/删除/导出，可为 nil）
	Marketplace         *marketplace.Service                                                     // 插件市场服务（可为 nil）
	QueryLogs           func(f querylog.Filter) []querylog.Entry                                 // AI Query 日志（可为 nil）
	QueryLogSummaries   func(f querylog.Filter) []querylog.Summary                               // Query 日志的轻量列表投影（可为 nil）
	QueryLogDetail      func(id string) (querylog.Entry, bool)                                   // 单条 Query 日志的完整详情（可为 nil）
	QueryLogsStats      func(f querylog.Filter) []querylog.StatRow                               // Query 日志的轻量统计行（可为 nil）
	QueryLogsClear      func(f querylog.Filter) int                                              // 清除 AI Query 日志（可为 nil）
	AgentTasks          func(limit int) []AgentTaskView                                          // AI 后台任务注册表（新在前，可为 nil）
	AgentTaskDetail     func(id string) (AgentTaskView, bool)                                    // 单个后台任务完整详情（可为 nil）
	AgentTasksExport    func(f plugininfo.AgentTaskFilter) []AgentTaskView                       // 后台任务日志导出（可为 nil）
	AgentTasksClear     func(f plugininfo.AgentTaskFilter) int                                   // 清除已结束的后台任务日志（可为 nil）
	AgentGoals          func() []AgentGoalView                                                   // 当前 active 的会话目标（可为 nil）
	ConsoleLogs         func(limit int, beforeID uint64) []consollog.Entry                       // 控制台日志（slog + log 输出，可为 nil）
	QRLogins            []QRLoginChannel                                                         // 支持扫码登录的平台适配器（如微信；可为 nil）
	Logger              *slog.Logger
}

// Server 面板 HTTP 服务。
type Server struct {
	opt     Options
	auth    *authManager
	mux     *http.ServeMux
	started time.Time
	balance balanceCache
	// mediaHTTP 媒体代理使用的 HTTP 客户端；为空时用默认的 msgLogMediaClient
	// （仅测试注入，面板运行时不设置）。
	mediaHTTP *http.Client
}

// NewServer 创建面板服务。Options.Listen 为空时默认 127.0.0.1:7700。
func NewServer(opt Options) *Server {
	if opt.Listen == "" {
		opt.Listen = "127.0.0.1:7700"
	}
	if opt.Logger == nil {
		opt.Logger = slog.Default()
	}
	s := &Server{opt: opt, mux: http.NewServeMux(), started: time.Now()}
	s.auth = newAuthManager(opt.Persistent, opt.Logger)
	s.routes()
	startCPUSampler() // 后台持续采样 CPU，为负载图提供服务端缓存的历史曲线
	return s
}

// Run 启动 HTTP 服务（阻塞），通常以 goroutine 调用。
func (s *Server) Run() {
	s.opt.Logger.Info("Web 控制面板已启动", "listen", s.opt.Listen, "url", "http://"+s.opt.Listen)
	srv := &http.Server{
		Addr:              s.opt.Listen,
		Handler:           s.mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		s.opt.Logger.Error("Web 控制面板启动失败", "error", err)
	}
}

func (s *Server) routes() {
	s.mux.HandleFunc("POST /api/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/logout", s.handleLogout)
	s.mux.Handle("GET /api/me", s.requireAuth(http.HandlerFunc(s.handleMe)))
	s.mux.Handle("POST /api/setup/complete", s.requireAuth(http.HandlerFunc(s.handleSetupComplete)))
	s.mux.Handle("PUT /api/password", s.requireAuth(http.HandlerFunc(s.handleChangePassword)))
	s.mux.Handle("GET /api/config/schema", s.requireAuth(http.HandlerFunc(s.handleConfigSchema)))
	s.mux.Handle("GET /api/config", s.requireAuth(http.HandlerFunc(s.handleConfigGet)))
	s.mux.Handle("GET /api/config/export", s.requireAuth(http.HandlerFunc(s.handleConfigExport)))
	s.mux.Handle("PUT /api/config", s.requireAuth(http.HandlerFunc(s.handleConfigPut)))
	s.mux.Handle("GET /api/config/presets", s.requireAuth(http.HandlerFunc(s.handlePresetList)))
	s.mux.Handle("POST /api/config/presets", s.requireAuth(http.HandlerFunc(s.handlePresetSave)))
	s.mux.Handle("POST /api/config/presets/{name}/apply", s.requireAuth(http.HandlerFunc(s.handlePresetApply)))
	s.mux.Handle("DELETE /api/config/presets/{name}", s.requireAuth(http.HandlerFunc(s.handlePresetDelete)))
	s.mux.Handle("GET /api/files/{name}", s.requireAuth(http.HandlerFunc(s.handleFileGet)))
	s.mux.Handle("PUT /api/files/{name}", s.requireAuth(http.HandlerFunc(s.handleFilePut)))
	s.mux.Handle("GET /api/status", s.requireAuth(http.HandlerFunc(s.handleStatus)))
	s.mux.Handle("GET /api/host", s.requireAuth(http.HandlerFunc(s.handleHost)))
	s.mux.Handle("GET /api/plugins", s.requireAuth(http.HandlerFunc(s.handlePlugins)))
	s.mux.Handle("GET /api/contact/sources", s.requireAuth(http.HandlerFunc(s.handleContactSources)))
	s.mux.Handle("GET /api/contacts", s.requireAuth(http.HandlerFunc(s.handleContacts)))
	s.mux.Handle("GET /api/tasklogs", s.requireAuth(http.HandlerFunc(s.handleTaskLogs)))
	// 单条执行日志完整详情（触发内容 / 工具调用 / 回复）：列表只返回摘要，点击行时再取
	s.mux.Handle("GET /api/tasklogs/{id}", s.requireAuth(http.HandlerFunc(s.handleTaskLogDetail)))
	s.mux.Handle("GET /api/tasklogs/export", s.requireAuth(http.HandlerFunc(s.handleTaskLogsExport)))
	s.mux.Handle("DELETE /api/tasklogs", s.requireAuth(http.HandlerFunc(s.handleTaskLogsClear)))
	s.mux.Handle("GET /api/msglogs", s.requireAuth(http.HandlerFunc(s.handleMsgLogs)))
	s.mux.Handle("DELETE /api/msglogs", s.requireAuth(http.HandlerFunc(s.handleMsgLogDelete)))
	s.mux.Handle("GET /api/msglogs/sessions", s.requireAuth(http.HandlerFunc(s.handleMsgLogSessions)))
	s.mux.Handle("GET /api/msglogs/media", s.requireAuth(http.HandlerFunc(s.handleMsgLogMedia)))
	s.mux.Handle("GET /api/msglogs/media/link", s.requireAuth(http.HandlerFunc(s.handleMsgLogMediaLink)))
	s.mux.Handle("GET /api/querylogs", s.requireAuth(http.HandlerFunc(s.handleQueryLogs)))
	// 单条 Query 日志完整详情（工具调用结果 / 回复）：列表只返回摘要，点击行时再取
	s.mux.Handle("GET /api/querylogs/{id}", s.requireAuth(http.HandlerFunc(s.handleQueryLogDetail)))
	s.mux.Handle("GET /api/querylogs/export", s.requireAuth(http.HandlerFunc(s.handleQueryLogsExport)))
	s.mux.Handle("DELETE /api/querylogs", s.requireAuth(http.HandlerFunc(s.handleQueryLogsClear)))
	s.mux.Handle("GET /api/consolelogs", s.requireAuth(http.HandlerFunc(s.handleConsoleLogs)))
	s.mux.Handle("GET /api/oplogs", s.requireAuth(http.HandlerFunc(s.handleOpLogs)))
	s.mux.Handle("GET /api/tokenstats", s.requireAuth(http.HandlerFunc(s.handleTokenStats)))
	s.mux.Handle("GET /api/balance", s.requireAuth(http.HandlerFunc(s.handleBalance)))
	s.mux.Handle("GET /api/tokenstats/detail", s.requireAuth(http.HandlerFunc(s.handleTokenStatsDetail)))
	s.mux.Handle("GET /api/agent-tasks", s.requireAuth(http.HandlerFunc(s.handleAgentTasks)))
	// 单任务详情（任务指令 / 结果 / 错误 / Meta）：列表只返回轻量字段，点击行时再取
	s.mux.Handle("GET /api/agent-tasks/{id}", s.requireAuth(http.HandlerFunc(s.handleAgentTaskDetail)))
	s.mux.Handle("GET /api/agent-tasks/export", s.requireAuth(http.HandlerFunc(s.handleAgentTasksExport)))
	s.mux.Handle("DELETE /api/agent-tasks", s.requireAuth(http.HandlerFunc(s.handleAgentTasksClear)))
	s.mux.Handle("GET /api/agent-goals", s.requireAuth(http.HandlerFunc(s.handleAgentGoals)))
	s.mux.Handle("GET /api/clocks", s.requireAuth(http.HandlerFunc(s.handleClockList)))
	s.mux.Handle("POST /api/clocks", s.requireAuth(http.HandlerFunc(s.handleClockCreate)))
	s.mux.Handle("PUT /api/clocks/{id}", s.requireAuth(http.HandlerFunc(s.handleClockUpdate)))
	s.mux.Handle("DELETE /api/clocks/{id}", s.requireAuth(http.HandlerFunc(s.handleClockDelete)))
	s.mux.Handle("GET /api/skills", s.requireAuth(http.HandlerFunc(s.handleSkillList)))
	s.mux.Handle("POST /api/skills", s.requireAuth(http.HandlerFunc(s.handleSkillUpload)))
	s.mux.Handle("GET /api/skills/{name}", s.requireAuth(http.HandlerFunc(s.handleSkillDetail)))
	s.mux.Handle("DELETE /api/skills/{name}", s.requireAuth(http.HandlerFunc(s.handleSkillDelete)))
	s.mux.Handle("POST /api/skills/{name}/toggle", s.requireAuth(http.HandlerFunc(s.handleSkillToggle)))
	s.mux.Handle("GET /api/memory/scopes", s.requireAuth(http.HandlerFunc(s.handleMemoryScopes)))
	s.mux.Handle("GET /api/memory/list", s.requireAuth(http.HandlerFunc(s.handleMemoryList)))
	s.mux.Handle("POST /api/memory", s.requireAuth(http.HandlerFunc(s.handleMemoryCreate)))
	s.mux.Handle("PUT /api/memory", s.requireAuth(http.HandlerFunc(s.handleMemoryUpdate)))
	s.mux.Handle("DELETE /api/memory", s.requireAuth(http.HandlerFunc(s.handleMemoryDelete)))
	s.mux.Handle("POST /api/memory/batch-delete", s.requireAuth(http.HandlerFunc(s.handleMemoryBatchDelete)))

	s.mux.Handle("GET /api/team/roles", s.requireAuth(http.HandlerFunc(s.handleTeamRoles)))
	s.mux.Handle("GET /api/team/scopes", s.requireAuth(http.HandlerFunc(s.handleTeamScopes)))
	s.mux.Handle("GET /api/team/list", s.requireAuth(http.HandlerFunc(s.handleTeamList)))
	s.mux.Handle("POST /api/team", s.requireAuth(http.HandlerFunc(s.handleTeamCreate)))
	s.mux.Handle("PUT /api/team", s.requireAuth(http.HandlerFunc(s.handleTeamUpdate)))
	s.mux.Handle("DELETE /api/team", s.requireAuth(http.HandlerFunc(s.handleTeamDelete)))
	s.mux.Handle("GET /api/quota", s.requireAuth(http.HandlerFunc(s.handleQuota)))
	s.mux.Handle("POST /api/quota/reset", s.requireAuth(http.HandlerFunc(s.handleQuotaReset)))
	s.mux.Handle("GET /api/knowledge/scopes", s.requireAuth(http.HandlerFunc(s.handleKnowledgeScopes)))
	s.mux.Handle("GET /api/knowledge/list", s.requireAuth(http.HandlerFunc(s.handleKnowledgeList)))
	s.mux.Handle("POST /api/knowledge", s.requireAuth(http.HandlerFunc(s.handleKnowledgeCreate)))
	s.mux.Handle("PUT /api/knowledge", s.requireAuth(http.HandlerFunc(s.handleKnowledgeUpdate)))
	s.mux.Handle("DELETE /api/knowledge", s.requireAuth(http.HandlerFunc(s.handleKnowledgeDelete)))
	s.mux.Handle("POST /api/knowledge/batch-delete", s.requireAuth(http.HandlerFunc(s.handleKnowledgeBatchDelete)))
	s.mux.Handle("GET /api/qrlogin/sources", s.requireAuth(http.HandlerFunc(s.handleQRLoginSources)))
	s.mux.Handle("POST /api/qrlogin/{platform}/start", s.requireAuth(http.HandlerFunc(s.handleQRLoginStart)))
	s.mux.Handle("GET /api/qrlogin/{platform}/status", s.requireAuth(http.HandlerFunc(s.handleQRLoginStatus)))
	s.mux.Handle("POST /api/qrlogin/{platform}/verify", s.requireAuth(http.HandlerFunc(s.handleQRLoginVerify)))
	s.mux.Handle("POST /api/restart", s.requireAuth(http.HandlerFunc(s.handleRestart)))
	s.mux.Handle("POST /api/restart/cancel", s.requireAuth(http.HandlerFunc(s.handleRestartCancel)))
	s.mux.Handle("GET /api/restart/status", s.requireAuth(http.HandlerFunc(s.handleRestartStatus)))
	s.registerChatConsoleRoutes()
	s.registerContextRoutes()
	s.mux.Handle("GET /api/update/info", s.requireAuth(http.HandlerFunc(s.handleUpdateInfo)))
	s.mux.Handle("POST /api/update/start", s.requireAuth(http.HandlerFunc(s.handleUpdateStart)))
	s.mux.Handle("GET /api/update/status", s.requireAuth(http.HandlerFunc(s.handleUpdateStatus)))
	s.mux.Handle("GET /api/marketplace/info", s.requireAuth(http.HandlerFunc(s.handleMarketplaceInfo)))
	s.mux.Handle("GET /api/marketplace/plugins", s.requireAuth(http.HandlerFunc(s.handleMarketplaceList)))
	s.mux.Handle("GET /api/marketplace/plugins/{id}", s.requireAuth(http.HandlerFunc(s.handleMarketplaceDetail)))
	s.mux.Handle("POST /api/marketplace/install", s.requireAuth(http.HandlerFunc(s.handleMarketplaceInstall)))
	s.mux.Handle("POST /api/marketplace/uninstall", s.requireAuth(http.HandlerFunc(s.handleMarketplaceUninstall)))
	s.mux.Handle("POST /api/marketplace/batch", s.requireAuth(http.HandlerFunc(s.handleMarketplaceBatch)))
	s.mux.Handle("POST /api/marketplace/rollback", s.requireAuth(http.HandlerFunc(s.handleMarketplaceRollback)))
	s.mux.Handle("GET /api/marketplace/status", s.requireAuth(http.HandlerFunc(s.handleMarketplaceStatus)))
	s.mux.Handle("POST /api/marketplace/oauth/start", s.requireAuth(http.HandlerFunc(s.handleMarketplaceOAuthStart)))
	s.mux.Handle("GET /api/marketplace/oauth/status", s.requireAuth(http.HandlerFunc(s.handleMarketplaceOAuthStatus)))
	s.mux.Handle("POST /api/marketplace/oauth/cancel", s.requireAuth(http.HandlerFunc(s.handleMarketplaceOAuthCancel)))
	s.mux.Handle("/", s.spaHandler())
}

// spaHandler 提供内嵌的前端静态资源，未命中路径回退到 index.html（SPA 路由）。
func (s *Server) spaHandler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return http.NotFoundHandler()
	}
	fileServer := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}
		if _, err := fs.Stat(sub, path); err != nil {
			r.URL.Path = "/"
			path = "index.html"
		}
		// 带内容哈希的资源可长缓存；index.html 必须每次回源校验，否则前端更新后用户仍加载旧版本
		if path == "index.html" {
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=604800")
		}
		fileServer.ServeHTTP(w, r)
	})
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

// requireAuth 校验会话 Cookie；会话被滑动续期时同步刷新 Cookie 过期时间。
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		valid, renewed := s.auth.ValidSession(cookie.Value)
		if !valid {
			writeError(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		if renewed {
			http.SetCookie(w, &http.Cookie{
				Name:     sessionCookieName,
				Value:    cookie.Value,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
				Expires:  time.Now().Add(sessionTTL),
			})
		}
		next.ServeHTTP(w, r)
	})
}

// ---- auth handlers ----

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	ip := clientIP(r)
	// 防爆破：来源处于锁定期时直接拒绝
	if locked, remain := s.auth.guard.locked(ip); locked {
		s.opt.Logger.Warn("面板登录被拒绝（来源锁定中）", "ip", ip, "retry_after", remain.Round(time.Second))
		w.Header().Set("Retry-After", strconv.Itoa(int(remain.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("失败次数过多，请约 %d 分钟后再试", int(remain.Minutes())+1))
		return
	}
	if !s.auth.CheckPassword(req.Password) {
		lockedNow, lockDur := s.auth.guard.recordFail(ip)
		time.Sleep(loginFailDelay) // 固定延迟，拖慢在线爆破
		if lockedNow {
			s.opt.Logger.Warn("面板登录连续失败，来源已锁定", "ip", ip, "lock_duration", lockDur)
			w.Header().Set("Retry-After", strconv.Itoa(int(lockDur.Seconds())))
			writeError(w, http.StatusTooManyRequests, fmt.Sprintf("失败次数过多，已锁定 %d 分钟", int(lockDur.Minutes())))
			return
		}
		s.opt.Logger.Warn("面板登录失败：密码错误", "ip", ip)
		oplog.Record(oplog.CategoryAuth, "login_fail", "面板登录失败（密码错误），IP: "+ip)
		writeError(w, http.StatusUnauthorized, "密码错误")
		return
	}
	s.auth.guard.recordSuccess(ip)
	s.opt.Logger.Info("面板登录成功", "ip", ip)
	oplog.Record(oplog.CategoryAuth, "login", "面板登录成功，IP: "+ip)
	token := s.auth.NewSession()
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Now().Add(sessionTTL),
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		s.auth.DropSession(cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: "", Path: "/", MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"setup_required": s.opt.Config.SetupPending(),
		// 前端据此决定消息日志里的图片是否先由浏览器直连平台 CDN
		"media_direct": s.mediaDirect(),
	})
}

// mediaDirect 读取「消息日志图片优先由浏览器直连平台 CDN」开关。
// 未配置时默认开启：直连失败前端会自动回退到媒体代理，代理兜底续签，
// 不影响最终能否看到图片。
func (s *Server) mediaDirect() bool {
	if s.opt.Config == nil {
		return true
	}
	if v, ok := s.opt.Config.Get("bot.admin_panel.media_direct"); ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return true
}

// handleSetupComplete 标记首次设置向导完成（或跳过）。
func (s *Server) handleSetupComplete(w http.ResponseWriter, _ *http.Request) {
	s.opt.Config.CompleteSetup()
	oplog.Record(oplog.CategorySystem, "setup_complete", "首次设置向导已完成")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NewPassword string `json:"new_password"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if len(req.NewPassword) < 6 {
		writeError(w, http.StatusBadRequest, "新密码长度至少 6 位")
		return
	}
	if !s.auth.SetPassword(req.NewPassword) {
		writeError(w, http.StatusInternalServerError, "密码保存失败")
		return
	}
	// 修改密码后销毁所有会话（含当前），强制使用新密码重新登录
	s.auth.DropAllSessions()
	oplog.Record(oplog.CategoryAuth, "password_change", "面板密码已修改，IP: "+clientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- config handlers ----

func (s *Server) handleConfigSchema(w http.ResponseWriter, _ *http.Request) {
	// 表单元信息来自配置注册表（框架 + 各插件 ConfigRegistrar 动态注册），
	// 新增/移除插件无需改动面板代码。
	writeJSON(w, http.StatusOK, pluginconfig.Fields())
}

func (s *Server) handleConfigGet(w http.ResponseWriter, _ *http.Request) {
	all := s.opt.Config.All()
	for _, f := range pluginconfig.Fields() {
		if !f.Sensitive {
			continue
		}
		if v, ok := all[f.Key]; ok {
			if str, ok2 := v.(string); ok2 && str != "" {
				all[f.Key] = maskPlaceholder
			}
		}
	}
	writeJSON(w, http.StatusOK, all)
}

// handleConfigExport 导出完整配置为 JSON 文件下载。
// 与 GET /api/config 不同，敏感字段（密钥/Token 等）不掩码、保留真实值，
// 便于备份与迁移；接口需要登录，响应标记 no-store 并携带下载文件名。
func (s *Server) handleConfigExport(w http.ResponseWriter, _ *http.Request) {
	data, err := json.MarshalIndent(s.opt.Config.All(), "", "  ")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "导出配置失败")
		return
	}
	filename := fmt.Sprintf("aniabot-config-%s.json", time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleConfigPut(w http.ResponseWriter, r *http.Request) {
	var updates map[string]any
	if err := readJSON(r, &updates); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误（需要 JSON 对象）")
		return
	}
	var deleted []string
	var rejected []string
	for k, v := range updates {
		// 内部元数据键（meta.*）一律拒绝：它们不是用户配置，删除 meta.initialized
		// 会让下次启动重新执行 seedDefaults()——而它对模板里每个键都是无条件写入，
		// 等于把全部用户配置覆盖回默认值。面板/预设本就不该触碰这些键。
		if strings.HasPrefix(k, "meta.") || k == "" {
			rejected = append(rejected, k)
			delete(updates, k)
			continue
		}
		// null 表示删除该键（可选参数清空=恢复未配置语义，不再向下游传）
		if v == nil {
			if s.opt.Config.Delete(k) {
				deleted = append(deleted, k)
			}
			delete(updates, k)
			continue
		}
		// 敏感字段传回掩码占位符表示未修改，跳过
		if str, ok := v.(string); ok && str == maskPlaceholder {
			delete(updates, k)
			continue
		}
		// 面板关键配置不允许置空 listen
		if k == "bot.admin_panel.listen" {
			if str, ok := v.(string); !ok || str == "" {
				delete(updates, k)
			}
		}
	}
	if len(rejected) > 0 {
		// 排序保证提示稳定（map 遍历顺序随机）
		sort.Strings(rejected)
		if s.opt.Logger != nil {
			s.opt.Logger.Warn("面板配置写入包含内部元数据键，已拒绝", "keys", strings.Join(rejected, ","))
		}
	}
	if len(updates) == 0 && len(deleted) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "need_restart": true})
		return
	}
	if len(updates) > 0 {
		if err := s.opt.Config.SetMany(updates); err != nil {
			writeError(w, http.StatusInternalServerError, "配置保存失败: "+err.Error())
			return
		}
	}
	keys := make([]string, 0, len(updates)+len(deleted))
	for k := range updates {
		keys = append(keys, k)
	}
	keys = append(keys, deleted...)
	sort.Strings(keys)
	detail := "面板更新配置（" + strconv.Itoa(len(keys)) + " 项）"
	if len(deleted) > 0 {
		detail += "，清空 " + strconv.Itoa(len(deleted)) + " 项"
	}
	detail += ": " + strings.Join(keys, ", ")
	s.opt.Logger.Info("配置已通过 Web 面板更新", "keys", len(keys), "deleted", len(deleted))
	oplog.Record(oplog.CategoryConfig, "config_update", detail)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "need_restart": true})
}

// ---- file handlers（MCP / Prompt 覆盖 / 钩子 / 自定义命令 JSON） ----

var fileKeys = map[string]string{
	"mcp":      configstore.KeyMCPJSON,
	"prompt":   configstore.KeyPromptJSON,
	"hooks":    configstore.KeyHooksJSON,
	"commands": configstore.KeyCommandsJSON,
}

func (s *Server) handleFileGet(w http.ResponseWriter, r *http.Request) {
	key, ok := fileKeys[r.PathValue("name")]
	if !ok {
		writeError(w, http.StatusNotFound, "未知文件")
		return
	}
	v, _ := s.opt.Config.Get(key)
	str, _ := v.(string)
	writeJSON(w, http.StatusOK, map[string]string{"content": str})
}

func (s *Server) handleFilePut(w http.ResponseWriter, r *http.Request) {
	key, ok := fileKeys[r.PathValue("name")]
	if !ok {
		writeError(w, http.StatusNotFound, "未知文件")
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	// 非空内容必须是合法 JSON
	if strings.TrimSpace(req.Content) != "" && !json.Valid([]byte(req.Content)) {
		writeError(w, http.StatusBadRequest, "内容不是合法的 JSON")
		return
	}
	if err := s.opt.Config.Set(key, req.Content); err != nil {
		writeError(w, http.StatusInternalServerError, "保存失败")
		return
	}
	// prompt/hooks/commands 由 AI 插件按 TTL 热重读，保存后数秒内生效无需重启；
	// mcp 仍需要重启 Bot 后生效
	needRestart := key != configstore.KeyPromptJSON && key != configstore.KeyHooksJSON && key != configstore.KeyCommandsJSON
	oplog.Record(oplog.CategoryConfig, "file_update", "面板修改扩展配置文件: "+r.PathValue("name"))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "need_restart": needRestart})
}

// ---- status / list handlers ----

type pluginDTO struct {
	Name      string `json:"name"`
	HelpWords string `json:"help_words"`
	AdminOnly bool   `json:"admin_only"`
	Author    string `json:"author"`
	Version   string `json:"version"`
}

func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	adapterStatus := "unknown"
	if s.opt.Adapter != nil {
		adapterStatus = s.opt.Adapter()
	}
	adapterDetail := ""
	if s.opt.AdapterDetail != nil {
		adapterDetail = s.opt.AdapterDetail()
	}
	adapters := []AdapterStatus{}
	if s.opt.AdapterStatuses != nil {
		adapters = s.opt.AdapterStatuses()
	}
	uptime := time.Since(s.opt.Bot.StartTime())
	restartState := sysrestart.RestartState()
	writeJSON(w, http.StatusOK, map[string]any{
		"uptime_sec":      int64(uptime.Seconds()),
		"started_at":      s.opt.Bot.StartTime().Format(time.RFC3339),
		"goroutines":      s.opt.Bot.GoroutineNum(),
		"adapter_status":  adapterStatus,
		"adapter_detail":  adapterDetail,
		"adapters":        adapters,
		"plugin_count":    len(s.opt.Bot.GetPluginList()),
		"busy_tasks":      restartState.Busy,
		"restart_pending": restartState.Pending,
	})
}

// handleHost 返回主机硬件配置与运行状态（CPU / 内存占用、系统信息等）。
func (s *Server) handleHost(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, collectHost())
}

func (s *Server) handlePlugins(w http.ResponseWriter, _ *http.Request) {
	list := s.opt.Bot.GetPluginList()
	dtos := make([]pluginDTO, 0, len(list))
	for _, p := range list {
		dtos = append(dtos, pluginDTO{
			Name: p.Name, HelpWords: p.HelpWords,
			AdminOnly: p.AdminOnly, Author: p.Author, Version: p.Version,
		})
	}
	writeJSON(w, http.StatusOK, dtos)
}

// handleContactSources 返回支持通讯录（群/好友列表）的适配器列表。
// 只含实现了 adapter.ContactsExt 的已启用适配器；前端据此渲染平台标签页。
func (s *Server) handleContactSources(w http.ResponseWriter, _ *http.Request) {
	type sourceDTO struct {
		Adapter  string `json:"adapter"`
		Platform string `json:"platform"`
	}
	out := make([]sourceDTO, 0, len(s.opt.Contacts))
	for _, c := range s.opt.Contacts {
		out = append(out, sourceDTO{Adapter: c.Name, Platform: c.Platform})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleContacts 返回指定适配器的群列表或好友列表。
// 查询参数：adapter（适配器名，必填）、kind（groups/friends，默认 groups）。
func (s *Server) handleContacts(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("adapter")
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		kind = "groups"
	}
	if kind != "groups" && kind != "friends" {
		writeError(w, http.StatusBadRequest, "kind 仅支持 groups / friends")
		return
	}
	var src *ContactSource
	for i := range s.opt.Contacts {
		if s.opt.Contacts[i].Name == name {
			src = &s.opt.Contacts[i]
			break
		}
	}
	if src == nil {
		writeError(w, http.StatusBadRequest, "适配器不支持通讯录或未启用")
		return
	}
	if kind == "friends" {
		friends, ok := src.Contacts.GetFriendList()
		if !ok || friends == nil {
			writeError(w, http.StatusBadGateway, "获取好友列表失败（适配器未连接？）")
			return
		}
		writeJSON(w, http.StatusOK, friends)
		return
	}
	groups, ok := src.Contacts.GetGroupList()
	if !ok || groups == nil {
		writeError(w, http.StatusBadGateway, "获取群列表失败（适配器未连接？）")
		return
	}
	writeJSON(w, http.StatusOK, groups)
}

// parseTaskLogFilter 解析定时任务执行日志的过滤条件（不含分页参数）。
// 返回错误说明文本（非空表示参数非法）。
func parseTaskLogFilter(r *http.Request) (tasklog.Filter, string) {
	q := r.URL.Query()
	f := tasklog.Filter{
		TargetType: q.Get("target_type"),
		TargetID:   q.Get("target_id"),
		TaskID:     q.Get("task_id"),
		Status:     tasklog.Status(q.Get("status")),
		Keyword:    q.Get("keyword"),
	}
	if f.TargetType != "" && f.TargetType != "group" && f.TargetType != "friend" {
		return f, "target_type 仅支持 group / friend"
	}
	switch f.Status {
	case "", tasklog.StatusRunning, tasklog.StatusSuccess, tasklog.StatusTimeout, tasklog.StatusError, tasklog.StatusInterrupted:
	default:
		return f, "status 仅支持 running / success / timeout / error / interrupted"
	}
	if v := q.Get("start"); v != "" {
		t, err := parseQueryTime(v)
		if err != nil {
			return f, "start 时间格式错误（支持 RFC3339 或 2006-01-02T15:04）"
		}
		f.Start = t
	}
	if v := q.Get("end"); v != "" {
		t, err := parseQueryTime(v)
		if err != nil {
			return f, "end 时间格式错误（支持 RFC3339 或 2006-01-02T15:04）"
		}
		f.End = t
	}
	if v := q.Get("before"); v != "" {
		if _, err := strconv.ParseUint(v, 36, 64); err != nil {
			return f, "before 游标格式错误（应为日志 ID）"
		}
		f.Before = v
	}
	return f, ""
}

// handleTaskLogs 按条件分页查询定时任务执行日志（新在前）。
// 支持查询参数：target_type（group/friend）、target_id（群号/QQ）、task_id（任务 ID）、
// status（running/success/timeout/error/interrupted）、start / end（RFC3339 或 datetime-local 格式）、
// keyword（匹配任务标题）、limit（每页条数，默认 50，最大 200）、
// before（分页游标：仅返回比该日志 ID 更旧的记录）。
// 响应：{"items": [...], "has_more": bool}。
//
// 列表只返回轻量摘要（不含触发内容 / 工具调用明细 / 回复）；单条完整记录由
// GET /api/tasklogs/{id} 在用户点击行时按需读取，避免拉取大文本拖慢页面。
func (s *Server) handleTaskLogs(w http.ResponseWriter, r *http.Request) {
	if s.opt.TaskLogs == nil && s.opt.TaskLogSummaries == nil {
		writePagedLogs(w, nil, false)
		return
	}
	f, msg := parseTaskLogFilter(r)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	limit := parsePageLimit(r.URL.Query().Get("limit"))
	// 多取一条判断是否还有下一页
	f.Limit = limit + 1
	if s.opt.TaskLogSummaries != nil {
		items := s.opt.TaskLogSummaries(f)
		hasMore := len(items) > limit
		if hasMore {
			items = items[:limit]
		}
		writePagedLogs(w, items, hasMore)
		return
	}
	items := s.opt.TaskLogs(f)
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	writePagedLogs(w, items, hasMore)
}

// handleTaskLogDetail 返回单条定时任务执行日志的完整记录（触发内容 / 工具调用
// 明细 / 回复 / 跳过原因）。路径参数为日志 ID；未启用数据源或记录不存在
// （含已被清除）时返回 404，面板据此提示。
func (s *Server) handleTaskLogDetail(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "日志 ID 不能为空")
		return
	}
	if s.opt.TaskLogDetail == nil {
		writeError(w, http.StatusNotFound, "定时任务日志详情功能未启用")
		return
	}
	item, ok := s.opt.TaskLogDetail(id)
	if !ok {
		writeError(w, http.StatusNotFound, "日志不存在或已被清除")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// handleTaskLogsExport 按当前筛选条件导出全部定时任务执行日志（JSON 文件下载）。
func (s *Server) handleTaskLogsExport(w http.ResponseWriter, r *http.Request) {
	if s.opt.TaskLogs == nil {
		writeError(w, http.StatusNotFound, "定时任务日志功能未启用")
		return
	}
	f, msg := parseTaskLogFilter(r)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// 导出不分页，保留全部命中记录
	f.Before, f.Limit = "", 0
	items := s.opt.TaskLogs(f)
	if items == nil {
		items = []tasklog.Entry{}
	}
	oplog.Record(oplog.CategorySystem, "task_log_export", fmt.Sprintf("面板导出定时任务执行日志 %d 条", len(items)))
	writeDownloadJSON(w, "tasklogs-"+time.Now().Format("20060102-150405")+".json", map[string]any{
		"exported_at": time.Now().Format(time.RFC3339),
		"total":       len(items),
		"items":       items,
	})
}

// handleTaskLogsClear 清除当前筛选条件下的定时任务执行日志（无筛选时清空全部）。
func (s *Server) handleTaskLogsClear(w http.ResponseWriter, r *http.Request) {
	if s.opt.TaskLogsClear == nil {
		writeError(w, http.StatusNotFound, "定时任务日志功能未启用")
		return
	}
	f, msg := parseTaskLogFilter(r)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	f.Before, f.Limit = "", 0
	n := s.opt.TaskLogsClear(f)
	s.opt.Logger.Info("定时任务执行日志已通过 Web 面板清除", "removed", n)
	oplog.Record(oplog.CategorySystem, "task_log_clear", fmt.Sprintf("面板清除定时任务执行日志 %d 条", n))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": n})
}

// handleMsgLogs 分页返回消息日志（群/好友/通知，新在前）。
// 支持的查询参数：
//   - limit：每页条数（默认 50，最大 200）
//   - before：分页游标，仅返回 ID 小于它的更旧日志
//   - session：会话键（g:/f:/n:system），仅返回该会话的日志
//   - after：增量游标，仅返回 ID 大于它的新日志（会话视图轮询用）
//
// 响应：{"items": [...], "has_more": bool}。
func (s *Server) handleMsgLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := parsePageLimit(q.Get("limit"))
	before, errMsg := parseLogID(q.Get("before"), "before")
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	// 会话视图：走按会话分页（侧栏选中某个群聊 / 私聊）
	if session := strings.TrimSpace(q.Get("session")); session != "" {
		if s.opt.MsgLogSessionPage == nil {
			writeError(w, http.StatusNotFound, "按会话查看消息日志未启用")
			return
		}
		after, errMsg := parseLogID(q.Get("after"), "after")
		if errMsg != "" {
			writeError(w, http.StatusBadRequest, errMsg)
			return
		}
		items := s.opt.MsgLogSessionPage(session, limit+1, before, after)
		hasMore := len(items) > limit
		if hasMore {
			items = items[:limit]
		}
		writePagedLogs(w, items, hasMore)
		return
	}

	if s.opt.MsgLogs == nil {
		writePagedLogs(w, nil, false)
		return
	}
	items := s.opt.MsgLogs(limit+1, before)
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	writePagedLogs(w, items, hasMore)
}

// handleMsgLogSessions 返回消息日志的会话摘要列表（面板左侧会话列表）。
// 响应：{"items": [{key, kind, last_text, last_time, ...}]}。
func (s *Server) handleMsgLogSessions(w http.ResponseWriter, r *http.Request) {
	if s.opt.MsgLogSessions == nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []msglog.Session{}})
		return
	}
	items := s.opt.MsgLogSessions()
	if items == nil {
		items = []msglog.Session{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleMsgLogDelete 删除消息日志（面板「消息日志」页右键删除）。
// 查询参数二选一：
//   - session=g:qq:1 / f:qq:2 / n:system：删除整个会话的日志，
//     响应 {"ok": true, "session": "...", "removed": N}
//   - id=123：删除单条日志，响应 {"ok": true, "id": 123}
//
// 只删面板留存的记录，不撤回平台原消息。
func (s *Server) handleMsgLogDelete(w http.ResponseWriter, r *http.Request) {
	if session := strings.TrimSpace(r.URL.Query().Get("session")); session != "" {
		s.handleMsgLogSessionDelete(w, session)
		return
	}
	if s.opt.MsgLogDelete == nil {
		writeError(w, http.StatusNotFound, "删除消息日志未启用")
		return
	}
	id, errMsg := parseLogID(r.URL.Query().Get("id"), "id")
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	if id == 0 {
		writeError(w, http.StatusBadRequest, "缺少要删除的消息日志 ID")
		return
	}
	if !s.opt.MsgLogDelete(id) {
		writeError(w, http.StatusNotFound, "该消息记录已不存在")
		return
	}
	s.opt.Logger.Info("消息日志已通过 Web 面板删除", "id", id)
	oplog.Record(oplog.CategorySystem, "msg_log_delete", fmt.Sprintf("面板删除消息日志 #%d", id))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

// maxMsgLogSessionKeyLen 会话键的长度上限（g:/f: + 平台 ID，n:system），
// 挡住明显异常的入参。
const maxMsgLogSessionKeyLen = 128

// handleMsgLogSessionDelete 删除一个会话的全部消息日志。
func (s *Server) handleMsgLogSessionDelete(w http.ResponseWriter, session string) {
	if s.opt.MsgLogDeleteSession == nil {
		writeError(w, http.StatusNotFound, "删除消息日志未启用")
		return
	}
	if len(session) > maxMsgLogSessionKeyLen {
		writeError(w, http.StatusBadRequest, "会话 ID 过长")
		return
	}
	removed := s.opt.MsgLogDeleteSession(session)
	if removed <= 0 {
		writeError(w, http.StatusNotFound, "该会话没有可删除的消息记录")
		return
	}
	s.opt.Logger.Info("消息会话日志已通过 Web 面板删除", "session", session, "removed", removed)
	oplog.Record(oplog.CategorySystem, "msg_log_session_delete",
		fmt.Sprintf("面板删除消息会话 %s 的 %d 条记录", session, removed))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "session": session, "removed": removed})
}

// maxMsgLogMediaBytes 面板媒体代理允许的最大响应体积（64MB）。
const maxMsgLogMediaBytes = 64 << 20

// msgLogMediaClient 抓取平台媒体地址的 HTTP 客户端：限制总超时与跳转次数，
// 并在每次跳转时重新校验目标主机（避免借跳转绕过内网限制）。
var msgLogMediaClient = &http.Client{
	Timeout: 30 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("跳转次数过多")
		}
		if !msgLogMediaHostAllowed(req.URL.Hostname()) {
			return errors.New("媒体地址指向内网")
		}
		return nil
	},
}

// handleMsgLogMedia 代理平台媒体地址（QQ/微信等 CDN 的图片与文件），
// 解决浏览器直连时的防盗链 / CORS / 混合内容问题，并提供附件下载：
//   - url      可选，http(s) 地址；为空时要求同时给出 entry+index（直接向平台申请）
//   - entry    可选，消息日志 ID（媒体地址过期时用于重新申请）
//   - index    可选，媒体在日志中的下标（默认 0）
//   - name     可选，下载时的文件名
//   - download 为 1 时以附件形式返回（Content-Disposition: attachment）
//
// 平台媒体地址（QQ 的 rkey 等）会过期：旧地址转发失败且给了 entry+index 时，
// 先通过 MsgLogMediaSource 续期再重试一次，面板回看历史消息仍能看到图片。
//
// 面板是管理员专用页面，此接口仍只允许 http(s)，并拒绝直连本机 / 私网 IP，
// 避免被当成内网探测代理。
func (s *Server) handleMsgLogMedia(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	entryID, index, hasRef, refErr := parseMsgLogMediaRef(q)
	if refErr != "" {
		writeError(w, http.StatusBadRequest, refErr)
		return
	}

	rawURL := strings.TrimSpace(q.Get("url"))
	u, status, errMsg := parseMsgLogMediaURL(rawURL)
	// 记录时就没拿到直链（或前端只给了日志引用）：直接向平台申请一次
	if u == nil && hasRef && rawURL == "" {
		if fresh, ok := s.msgLogMediaURL(entryID, index); ok {
			rawURL = fresh
			u, status, errMsg = parseMsgLogMediaURL(rawURL)
		}
	}
	if u == nil {
		if hasRef && rawURL == "" {
			writeError(w, http.StatusNotFound, "媒体地址已失效，且无法从平台重新获取")
			return
		}
		writeError(w, status, errMsg)
		return
	}

	resp, err := s.fetchMsgLogMedia(r.Context(), u)
	// 旧地址失效（rkey 过期、一次性下载链接已被使用）：续期后重试一次。
	// 浏览器已取消（切走页面 / 图片滚出视口）时不再打扰协议端。
	if err != nil && hasRef && r.Context().Err() == nil {
		if fresh, ok := s.msgLogMediaURL(entryID, index); ok && fresh != rawURL {
			if fu, _, _ := parseMsgLogMediaURL(fresh); fu != nil {
				if resp2, err2 := s.fetchMsgLogMedia(r.Context(), fu); err2 == nil {
					resp = resp2
					err = nil
				}
			}
		}
	}
	if err != nil {
		if r.Context().Err() == nil {
			writeError(w, http.StatusBadGateway, "获取媒体失败: "+err.Error())
		}
		return
	}
	defer resp.Body.Close()

	name := sanitizeMediaName(q.Get("name"))
	contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if contentType == "" {
		if ext := path.Ext(name); ext != "" {
			contentType = mime.TypeByExtension(ext)
		}
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if resp.ContentLength > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	if name != "" {
		disposition := "inline"
		if q.Get("download") == "1" {
			disposition = "attachment"
		}
		// RFC 5987：filename* 用 percent-encoding；QueryEscape 把空格写成 +，
		// 这里换回 %20，避免部分客户端把 + 当成文件名的一部分
		encoded := strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
		w.Header().Set("Content-Disposition", fmt.Sprintf(
			"%s; filename=%q; filename*=UTF-8''%s",
			disposition, mediaFallbackName(name), encoded,
		))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, maxMsgLogMediaBytes))
}

// handleMsgLogMediaLink 为过期媒体续签一个直链并用 302 交给浏览器：
// 图片字节由浏览器直接向平台 CDN 取，面板只承担一次很小的重定向请求，
// 不再「下载再上传」中转图片，回看历史消息时也不会占用服务器带宽。
//
// 只接受日志引用（entry+index），目标地址仍按媒体代理的规则校验（仅 http(s)、
// 拒绝本机 / 私网），避免把内网地址交给浏览器；关闭「消息图片直连」时不可用。
func (s *Server) handleMsgLogMediaLink(w http.ResponseWriter, r *http.Request) {
	if !s.mediaDirect() {
		writeError(w, http.StatusForbidden, "消息图片直连已关闭，请走媒体代理")
		return
	}
	entryID, index, hasRef, refErr := parseMsgLogMediaRef(r.URL.Query())
	if refErr != "" {
		writeError(w, http.StatusBadRequest, refErr)
		return
	}
	if !hasRef {
		writeError(w, http.StatusBadRequest, "缺少 entry 参数")
		return
	}
	fresh, ok := s.msgLogMediaURL(entryID, index)
	if !ok {
		writeError(w, http.StatusNotFound, "媒体地址已失效，且无法从平台重新获取")
		return
	}
	if _, status, errMsg := parseMsgLogMediaURL(fresh); errMsg != "" {
		writeError(w, status, errMsg)
		return
	}
	// 续签地址本身有有效期：重定向不能缓存，否则之后会一直跳到过期地址
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, fresh, http.StatusFound)
}

// msgLogMediaURL 向插件申请媒体续期地址；未提供续期能力时返回 false。
func (s *Server) msgLogMediaURL(entryID uint64, index int) (string, bool) {
	if s.opt.MsgLogMedia == nil {
		return "", false
	}
	return s.opt.MsgLogMedia(entryID, index)
}

// parseMsgLogMediaRef 解析媒体请求里的日志引用（entry / index）。
// 未提供 entry 时 has 为 false；格式非法时返回错误提示（面板退化为不支持续期）。
func parseMsgLogMediaRef(q url.Values) (entryID uint64, index int, has bool, errMsg string) {
	rawEntry := strings.TrimSpace(q.Get("entry"))
	if rawEntry == "" {
		return 0, 0, false, ""
	}
	entryID, err := strconv.ParseUint(rawEntry, 10, 64)
	if err != nil || entryID == 0 {
		return 0, 0, false, "entry 参数格式错误（应为日志 ID）"
	}
	if rawIndex := strings.TrimSpace(q.Get("index")); rawIndex != "" {
		n, err := strconv.Atoi(rawIndex)
		if err != nil || n < 0 {
			return 0, 0, false, "index 参数格式错误（应为非负整数）"
		}
		index = n
	}
	return entryID, index, true, ""
}

// parseMsgLogMediaURL 校验并解析媒体地址：只允许 http(s)，拒绝本机 / 私网。
// 校验失败时返回对应的 HTTP 状态码与错误提示。
func parseMsgLogMediaURL(raw string) (u *url.URL, status int, errMsg string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, http.StatusBadRequest, "url 参数必须是 http(s) 地址"
	}
	if !msgLogMediaHostAllowed(u.Hostname()) {
		return nil, http.StatusForbidden, "不允许代理本机或内网地址"
	}
	return u, 0, ""
}

// fetchMsgLogMedia 抓取媒体：只接受 2xx 且体积在上限内的响应。
func (s *Server) fetchMsgLogMedia(ctx context.Context, u *url.URL) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("无效的媒体地址")
	}
	// 部分 CDN 对无 UA / 无 Referer 的请求直接 403；UA 带浏览器前缀，Referer 用同源地址
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; AniaBot-Panel)")
	req.Header.Set("Referer", u.Scheme+"://"+u.Host+"/")
	req.Header.Set("Accept", "*/*")

	client := msgLogMediaClient
	if s.mediaHTTP != nil {
		client = s.mediaHTTP
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, fmt.Errorf("上游返回 HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxMsgLogMediaBytes {
		resp.Body.Close()
		return nil, errors.New("媒体文件过大（超过 64MB）")
	}
	return resp, nil
}

// parseLogID 解析日志游标（十进制日志 ID）；空串视为未提供（返回 0）。
func parseLogID(v, name string) (uint64, string) {
	if v == "" {
		return 0, ""
	}
	n, err := strconv.ParseUint(v, 10, 64)
	if err != nil {
		return 0, name + " 游标格式错误（应为数字日志 ID）"
	}
	return n, ""
}

// msgLogMediaHostAllowed 判断媒体代理是否允许访问该主机：拒绝 localhost 与
// 本机 / 私网 / 链路本地 IP 字面量。域名不做 DNS 解析（QQ、微信等媒体域名是
// 公网 CDN；局域网自建媒体服务仍可通过域名访问）。
func msgLogMediaHostAllowed(host string) bool {
	host = strings.ToLower(strings.Trim(host, "[]"))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsUnspecified())
	}
	return true
}

// sanitizeMediaName 清理下载文件名：去掉换行、引号、路径分隔符等会破坏响应头
// 或产生目录穿越的字符，并限制长度。
func sanitizeMediaName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	raw = strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', '"', '\\', '/', 0:
			return '_'
		}
		return r
	}, raw)
	if runes := []rune(raw); len(runes) > 120 {
		raw = string(runes[:120])
	}
	return raw
}

// mediaFallbackName 生成 Content-Disposition 的 ASCII 兜底文件名（老客户端
// 不支持 filename* 时使用）：仅保留后缀，前缀固定为 media。
func mediaFallbackName(name string) string {
	ext := strings.ToLower(path.Ext(name))
	ok := len(ext) > 1 && len(ext) <= 16
	for _, r := range ext[1:] {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') {
			ok = false
			break
		}
	}
	if ok {
		return "media" + ext
	}
	return "media"
}

// parseQueryLogFilter 解析 AI Query 日志的过滤条件（不含分页参数）。
// 返回错误说明文本（非空表示参数非法）。
func parseQueryLogFilter(r *http.Request) (querylog.Filter, string) {
	q := r.URL.Query()
	f := querylog.Filter{
		Kind:     q.Get("kind"),
		ChatType: q.Get("chat_type"),
		TargetID: q.Get("target_id"),
		Sender:   q.Get("sender"),
		Keyword:  q.Get("keyword"),
		TaskID:   q.Get("task_id"),
	}
	if f.Kind != "" && f.Kind != querylog.KindChat && f.Kind != querylog.KindProactive {
		return f, "kind 仅支持 chat / proactive"
	}
	if f.ChatType != "" && f.ChatType != querylog.ChatTypeGroup &&
		f.ChatType != querylog.ChatTypeFriend && f.ChatType != querylog.ChatTypePanel {
		return f, "chat_type 仅支持 group / friend / panel"
	}
	if v := q.Get("start"); v != "" {
		t, err := parseQueryTime(v)
		if err != nil {
			return f, "start 时间格式错误（支持 RFC3339 或 2006-01-02T15:04）"
		}
		f.Start = t
	}
	if v := q.Get("end"); v != "" {
		t, err := parseQueryTime(v)
		if err != nil {
			return f, "end 时间格式错误（支持 RFC3339 或 2006-01-02T15:04）"
		}
		f.End = t
	}
	if v := q.Get("before"); v != "" {
		if _, err := strconv.ParseUint(v, 36, 64); err != nil {
			return f, "before 游标格式错误（应为日志 ID）"
		}
		f.Before = v
	}
	return f, ""
}

// handleQueryLogs 按条件分页查询 AI Query 日志（新在前）。
// 支持查询参数：kind（chat / proactive，主动互动与普通对话区分）、
// chat_type（group/friend/panel，panel 为面板试聊）、target_id（群号/QQ）、
// sender（触发人 QQ）、keyword（匹配用户输入）、task_id（关联的后台任务 ID，
// 供「后台任务」页跳转定位）、start / end（RFC3339 或 datetime-local 格式）、
// limit（每页条数，默认 50，最大 200）、
// before（分页游标：仅返回比该日志 ID 更旧的记录）。
// 响应：{"items": [...], "has_more": bool}。
//
// 列表只返回轻量摘要（不含工具调用明细与最终回复）；单条完整记录由
// GET /api/querylogs/{id} 在用户点击行时按需读取，避免每次轮询传输大文本。
func (s *Server) handleQueryLogs(w http.ResponseWriter, r *http.Request) {
	if s.opt.QueryLogs == nil && s.opt.QueryLogSummaries == nil {
		writePagedLogs(w, nil, false)
		return
	}
	f, msg := parseQueryLogFilter(r)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	limit := parsePageLimit(r.URL.Query().Get("limit"))
	f.Limit = limit + 1
	if s.opt.QueryLogSummaries != nil {
		items := s.opt.QueryLogSummaries(f)
		hasMore := len(items) > limit
		if hasMore {
			items = items[:limit]
		}
		writePagedLogs(w, items, hasMore)
		return
	}
	items := s.opt.QueryLogs(f)
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	writePagedLogs(w, items, hasMore)
}

// handleQueryLogDetail 返回单条 Query 日志的完整记录（工具调用明细 / 最终回复 /
// 错误与说明）。路径参数为日志 ID；未启用数据源或记录不存在（含已被清除）时
// 返回 404，面板据此提示。
func (s *Server) handleQueryLogDetail(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "日志 ID 不能为空")
		return
	}
	if s.opt.QueryLogDetail == nil {
		writeError(w, http.StatusNotFound, "Query 日志详情功能未启用")
		return
	}
	item, ok := s.opt.QueryLogDetail(id)
	if !ok {
		writeError(w, http.StatusNotFound, "日志不存在或已被清除")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// handleQueryLogsExport 按当前筛选条件导出全部 Query 日志（JSON 文件下载）。
func (s *Server) handleQueryLogsExport(w http.ResponseWriter, r *http.Request) {
	if s.opt.QueryLogs == nil {
		writeError(w, http.StatusNotFound, "Query 日志功能未启用")
		return
	}
	f, msg := parseQueryLogFilter(r)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// 导出不分页，保留全部命中记录
	f.Before, f.Limit = "", 0
	items := s.opt.QueryLogs(f)
	if items == nil {
		items = []querylog.Entry{}
	}
	oplog.Record(oplog.CategorySystem, "query_log_export", fmt.Sprintf("面板导出 Query 日志 %d 条", len(items)))
	writeDownloadJSON(w, "querylogs-"+time.Now().Format("20060102-150405")+".json", map[string]any{
		"exported_at": time.Now().Format(time.RFC3339),
		"total":       len(items),
		"items":       items,
	})
}

// handleQueryLogsClear 清除当前筛选条件下的 Query 日志（无筛选时清空全部）。
func (s *Server) handleQueryLogsClear(w http.ResponseWriter, r *http.Request) {
	if s.opt.QueryLogsClear == nil {
		writeError(w, http.StatusNotFound, "Query 日志功能未启用")
		return
	}
	f, msg := parseQueryLogFilter(r)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	f.Before, f.Limit = "", 0
	n := s.opt.QueryLogsClear(f)
	s.opt.Logger.Info("Query 日志已通过 Web 面板清除", "removed", n)
	oplog.Record(oplog.CategorySystem, "query_log_clear", fmt.Sprintf("面板清除 Query 日志 %d 条", n))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": n})
}

// handleConsoleLogs 分页返回控制台日志（slog 结构化日志与标准库 log 输出，
// 新在前）。支持查询参数：limit（每页条数，默认 50，最大 200）、
// before（分页游标：仅返回 ID 小于它的更旧日志）。
// 响应：{"items": [...], "has_more": bool}。
func (s *Server) handleConsoleLogs(w http.ResponseWriter, r *http.Request) {
	if s.opt.ConsoleLogs == nil {
		writePagedLogs(w, nil, false)
		return
	}
	q := r.URL.Query()
	limit := parsePageLimit(q.Get("limit"))
	var before uint64
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "before 游标格式错误（应为数字日志 ID）")
			return
		}
		before = n
	}
	items := s.opt.ConsoleLogs(limit+1, before)
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	writePagedLogs(w, items, hasMore)
}

// handleOpLogs 按条件分页查询操作日志（面板与 AI 工具的管理操作审计，新在前）。
// 支持查询参数：category（操作分类，见 oplog.Category*）、start / end
// （RFC3339 或 datetime-local 格式）、keyword（匹配操作名 / 详情）、
// limit（每页条数，默认 50，最大 200）、before（分页游标：仅返回比该日志 ID 更旧的记录）。
// 响应：{"items": [...], "has_more": bool}。
func (s *Server) handleOpLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := oplog.Filter{
		Category: q.Get("category"),
		Keyword:  q.Get("keyword"),
	}
	if v := q.Get("start"); v != "" {
		t, err := parseQueryTime(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "start 时间格式错误（支持 RFC3339 或 2006-01-02T15:04）")
			return
		}
		f.Start = t
	}
	if v := q.Get("end"); v != "" {
		t, err := parseQueryTime(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "end 时间格式错误（支持 RFC3339 或 2006-01-02T15:04）")
			return
		}
		f.End = t
	}
	if v := q.Get("before"); v != "" {
		if _, err := strconv.ParseUint(v, 36, 64); err != nil {
			writeError(w, http.StatusBadRequest, "before 游标格式错误（应为日志 ID）")
			return
		}
		f.Before = v
	}
	limit := parsePageLimit(q.Get("limit"))
	f.Limit = limit + 1
	items := oplog.Query(f)
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	writePagedLogs(w, items, hasMore)
}

// parsePageLimit 解析分页大小：默认 50，最大 200；非法值取默认。
func parsePageLimit(v string) int {
	const (
		def = 50
		max = 200
	)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

// writePagedLogs 输出分页日志响应；items 为 nil（含 typed nil 切片）时序列化为空数组而非 null。
func writePagedLogs(w http.ResponseWriter, items any, hasMore bool) {
	if items == nil {
		items = []any{}
	} else if v := reflect.ValueOf(items); v.Kind() == reflect.Slice && v.IsNil() {
		items = []any{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":    items,
		"has_more": hasMore,
	})
}

// writeDownloadJSON 以 JSON 附件形式输出数据（日志导出用）。直接流式编码，
// 避免先把大日志完整序列化到内存。
func writeDownloadJSON(w http.ResponseWriter, filename string, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(payload); err != nil {
		// 响应头已发出，只能记录错误（正常情况下不可能失败）
		slog.Error("导出日志编码失败", "filename", filename, "error", err)
	}
}

// parseQueryTime 解析面板传来的时间：RFC3339，或 datetime-local 控件的
// "2006-01-02T15:04"（按本地时区解释）。
func parseQueryTime(v string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	return time.ParseInLocation("2006-01-02T15:04", v, time.Local)
}

// handleClockList 返回 AI 定时任务列表（功能未启用时返回空数组）。
func (s *Server) handleClockList(w http.ResponseWriter, _ *http.Request) {
	if s.opt.Clocks == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	tasks := s.opt.Clocks.ClockTasks()
	if tasks == nil {
		tasks = []plugininfo.ClockTaskInfo{}
	}
	writeJSON(w, http.StatusOK, tasks)
}

// handleClockCreate 新建定时任务。
func (s *Server) handleClockCreate(w http.ResponseWriter, r *http.Request) {
	if s.opt.Clocks == nil {
		writeError(w, http.StatusNotFound, "定时任务功能未启用")
		return
	}
	var req plugininfo.ClockTaskCreate
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	id, err := s.opt.Clocks.CreateClockTask(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.opt.Logger.Info("定时任务已通过 Web 面板创建", "task", id, "title", req.Title)
	oplog.Record(oplog.CategoryClock, "clock_create", "面板创建定时任务 "+id+"（"+req.Title+"）")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

// handleClockUpdate 编辑定时任务（仅更新请求体中提供的字段，含启用/停用）。
func (s *Server) handleClockUpdate(w http.ResponseWriter, r *http.Request) {
	if s.opt.Clocks == nil {
		writeError(w, http.StatusNotFound, "定时任务功能未启用")
		return
	}
	var req plugininfo.ClockTaskUpdate
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.Cron == nil && req.Title == nil && req.Content == nil && req.Note == nil &&
		req.TimeoutSec == nil && req.Enabled == nil && req.TargetType == nil &&
		req.TargetID == nil && req.RunOnce == nil {
		writeError(w, http.StatusBadRequest, "没有需要更新的字段")
		return
	}
	id := r.PathValue("id")
	if err := s.opt.Clocks.UpdateClockTask(id, req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.opt.Logger.Info("定时任务已通过 Web 面板更新", "task", id)
	oplog.Record(oplog.CategoryClock, "clock_update", "面板更新定时任务 "+id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleClockDelete 删除定时任务。
func (s *Server) handleClockDelete(w http.ResponseWriter, r *http.Request) {
	if s.opt.Clocks == nil {
		writeError(w, http.StatusNotFound, "定时任务功能未启用")
		return
	}
	id := r.PathValue("id")
	if err := s.opt.Clocks.DeleteClockTask(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.opt.Logger.Info("定时任务已通过 Web 面板删除", "task", id)
	oplog.Record(oplog.CategoryClock, "clock_delete", "面板删除定时任务 "+id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- skill handlers（AI skill 管理） ----

// skillUploadMaxBytes 限制上传的 zip 压缩包大小
const skillUploadMaxBytes = 32 << 20 // 32 MiB

// handleSkillList 返回 skill 列表、skills 目录与白名单（功能未启用时返回空）。
func (s *Server) handleSkillList(w http.ResponseWriter, _ *http.Request) {
	if s.opt.Skills == nil {
		writeJSON(w, http.StatusOK, map[string]any{"skills": []any{}, "dir": "", "whitelist": []string{}})
		return
	}
	skills, dir, whitelist := s.opt.Skills.SkillList()
	if skills == nil {
		skills = []plugininfo.SkillInfo{}
	}
	if whitelist == nil {
		whitelist = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"skills":    skills,
		"dir":       dir,
		"whitelist": whitelist,
	})
}

// handleSkillUpload 接收 multipart 表单中的 zip 压缩包（字段名 file），安装为 skill。
func (s *Server) handleSkillUpload(w http.ResponseWriter, r *http.Request) {
	if s.opt.Skills == nil {
		writeError(w, http.StatusNotFound, "skill 功能未启用")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, skillUploadMaxBytes)
	if err := r.ParseMultipartForm(skillUploadMaxBytes); err != nil {
		writeError(w, http.StatusBadRequest, "解析上传内容失败（文件过大？上限 32MB）")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "缺少上传文件（字段名 file）")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, "读取上传文件失败")
		return
	}
	if err := s.opt.Skills.SkillUpload(header.Filename, data); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.opt.Logger.Info("skill 已通过 Web 面板上传", "file", header.Filename)
	oplog.Record(oplog.CategorySkill, "skill_upload", "面板上传 skill: "+header.Filename)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleSkillDetail 返回指定 skill 的 SKILL.md 完整内容与附属文件信息。
func (s *Server) handleSkillDetail(w http.ResponseWriter, r *http.Request) {
	if s.opt.Skills == nil {
		writeError(w, http.StatusNotFound, "skill 功能未启用")
		return
	}
	src, ok := s.opt.Skills.(SkillDetailSource)
	if !ok {
		writeError(w, http.StatusNotFound, "skill 详情功能未启用")
		return
	}
	name := r.PathValue("name")
	detail, err := src.SkillDetail(name)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if detail.Files == nil {
		detail.Files = []plugininfo.SkillFileInfo{}
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleSkillDelete 按名称删除 skill（同时从磁盘移除）。
func (s *Server) handleSkillDelete(w http.ResponseWriter, r *http.Request) {
	if s.opt.Skills == nil {
		writeError(w, http.StatusNotFound, "skill 功能未启用")
		return
	}
	name := r.PathValue("name")
	if err := s.opt.Skills.SkillDelete(name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.opt.Logger.Info("skill 已通过 Web 面板删除", "skill", name)
	oplog.Record(oplog.CategorySkill, "skill_delete", "面板删除 skill: "+name)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleSkillToggle 启用/禁用外置 skill（内置 skill 不可禁用）。
// 禁用后 skill 描述不进入上下文、不可被 skill_read 读取，改动即时生效。
func (s *Server) handleSkillToggle(w http.ResponseWriter, r *http.Request) {
	if s.opt.Skills == nil {
		writeError(w, http.StatusNotFound, "skill 功能未启用")
		return
	}
	src, ok := s.opt.Skills.(SkillToggleSource)
	if !ok {
		writeError(w, http.StatusNotFound, "skill 启停功能未启用")
		return
	}
	name := r.PathValue("name")
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := readJSON(r, &body); err != nil || body.Enabled == nil {
		writeError(w, http.StatusBadRequest, `请求体需为 {"enabled": true|false}`)
		return
	}
	if err := src.SkillSetEnabled(name, *body.Enabled); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	action := "启用"
	if !*body.Enabled {
		action = "禁用"
	}
	s.opt.Logger.Info("skill 启停状态已通过 Web 面板修改", "skill", name, "enabled", *body.Enabled)
	oplog.Record(oplog.CategorySkill, "skill_toggle", "面板"+action+" skill: "+name)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- memory handlers（AI 长期记忆管理） ----

// handleMemoryScopes 返回已有记忆的会话 scope 列表及条数（功能未启用时返回空数组）。
// handleQuota 返回当日配额汇总（全局 + 各会话明细）。
func (s *Server) handleQuota(w http.ResponseWriter, _ *http.Request) {
	if s.opt.Quota == nil {
		writeError(w, http.StatusNotFound, "配额功能未启用")
		return
	}
	info, err := s.opt.Quota.QuotaSummary()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if info.Sessions == nil {
		info.Sessions = []plugininfo.QuotaSessionInfo{}
	}
	writeJSON(w, http.StatusOK, info)
}

// handleQuotaReset 清零配额计数，body 形如 {"scope":"g:123"|"f:123"|"all"}。
func (s *Server) handleQuotaReset(w http.ResponseWriter, r *http.Request) {
	if s.opt.Quota == nil {
		writeError(w, http.StatusNotFound, "配额功能未启用")
		return
	}
	var req struct {
		Scope string `json:"scope"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	if req.Scope == "" {
		writeError(w, http.StatusBadRequest, "scope 不能为空（g:会话ID / f:用户ID / all）")
		return
	}
	if err := s.opt.Quota.QuotaReset(req.Scope); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	oplog.Record(oplog.CategoryQuota, "quota_reset", "面板清零配额: "+req.Scope)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMemoryScopes(w http.ResponseWriter, _ *http.Request) {
	if s.opt.Memories == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	scopes := s.opt.Memories.MemoryScopes()
	if scopes == nil {
		scopes = []plugininfo.MemoryScopeInfo{}
	}
	writeJSON(w, http.StatusOK, scopes)
}

// handleMemoryList 返回指定 scope（query 参数 scope）的全部记忆。
func (s *Server) handleMemoryList(w http.ResponseWriter, r *http.Request) {
	if s.opt.Memories == nil {
		writeError(w, http.StatusNotFound, "记忆功能未启用")
		return
	}
	entries, err := s.opt.Memories.MemoryList(r.URL.Query().Get("scope"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if entries == nil {
		entries = []plugininfo.MemoryEntryInfo{}
	}
	writeJSON(w, http.StatusOK, entries)
}

// handleMemoryCreate 新增一条记忆。
func (s *Server) handleMemoryCreate(w http.ResponseWriter, r *http.Request) {
	if s.opt.Memories == nil {
		writeError(w, http.StatusNotFound, "记忆功能未启用")
		return
	}
	var req plugininfo.MemoryEntryUpsert
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	id, err := s.opt.Memories.MemoryCreate(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	oplog.Record(oplog.CategoryMemory, "memory_create", "面板新增记忆 "+req.Scope+"/"+id)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

// handleMemoryUpdate 按 ID 更新一条记忆。
func (s *Server) handleMemoryUpdate(w http.ResponseWriter, r *http.Request) {
	if s.opt.Memories == nil {
		writeError(w, http.StatusNotFound, "记忆功能未启用")
		return
	}
	var req plugininfo.MemoryEntryUpsert
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.opt.Memories.MemoryUpdate(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	oplog.Record(oplog.CategoryMemory, "memory_update", "面板更新记忆 "+req.Scope+"/"+req.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleMemoryDelete 按 ID 删除一条记忆（query 参数 scope 与 id）。
func (s *Server) handleMemoryDelete(w http.ResponseWriter, r *http.Request) {
	if s.opt.Memories == nil {
		writeError(w, http.StatusNotFound, "记忆功能未启用")
		return
	}
	q := r.URL.Query()
	if err := s.opt.Memories.MemoryDelete(q.Get("scope"), q.Get("id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	oplog.Record(oplog.CategoryMemory, "memory_delete", "面板删除记忆 "+q.Get("scope")+"/"+q.Get("id"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// batchDeleteRequest 是批量删除的请求体（记忆 / 知识库共用），ids 为同 scope 下的条目 ID。
type batchDeleteRequest struct {
	Scope string   `json:"scope"`
	IDs   []string `json:"ids"`
}

// deleteEach 逐条执行删除（数据源未实现批量接口时的回退），返回成功条数与首个错误。
// 不存在的条目（并发删除、列表滞后）跳过；只有一条都没删掉且出现错误时才返回该错误
// （如功能未启用），避免把「已删除一部分」误报为整体失败。
func deleteEach(ids []string, del func(id string) error) (int, error) {
	deleted := 0
	var firstErr error
	for _, id := range ids {
		if err := del(id); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		deleted++
	}
	if deleted == 0 && firstErr != nil {
		return 0, firstErr
	}
	return deleted, nil
}

// handleMemoryBatchDelete 批量删除多条记忆（body: {"scope":"g:123","ids":["a","b"]}）。
func (s *Server) handleMemoryBatchDelete(w http.ResponseWriter, r *http.Request) {
	if s.opt.Memories == nil {
		writeError(w, http.StatusNotFound, "记忆功能未启用")
		return
	}
	var req batchDeleteRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if strings.TrimSpace(req.Scope) == "" {
		writeError(w, http.StatusBadRequest, "scope 不能为空")
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "ids 不能为空")
		return
	}
	deleted, err := deleteMemories(s.opt.Memories, req.Scope, req.IDs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	oplog.Record(oplog.CategoryMemory, "memory_delete",
		fmt.Sprintf("面板批量删除记忆 %s/%d 条", req.Scope, deleted))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": deleted})
}

// deleteMemories 批量删除记忆：数据源实现 MemoryBatchDeleteSource 时一次删除，
// 否则逐条调用 MemoryDelete 回退（兼容只实现基础接口的插件）。
func deleteMemories(src MemorySource, scope string, ids []string) (int, error) {
	if batch, ok := src.(MemoryBatchDeleteSource); ok {
		return batch.MemoryDeleteMany(scope, ids)
	}
	return deleteEach(ids, func(id string) error { return src.MemoryDelete(scope, id) })
}

// ---- team handlers（Agent 团队管理） ----

// handleTeamRoles 返回预置团队成员角色列表（功能未启用时返回空数组）。
func (s *Server) handleTeamRoles(w http.ResponseWriter, _ *http.Request) {
	if s.opt.Teams == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	roles := s.opt.Teams.TeamRoles()
	if roles == nil {
		roles = []plugininfo.TeamRoleInfo{}
	}
	writeJSON(w, http.StatusOK, roles)
}

// handleTeamScopes 返回已有团队的会话 scope 列表及数量（功能未启用时返回空数组）。
func (s *Server) handleTeamScopes(w http.ResponseWriter, _ *http.Request) {
	if s.opt.Teams == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	scopes := s.opt.Teams.TeamScopes()
	if scopes == nil {
		scopes = []plugininfo.TeamScopeInfo{}
	}
	writeJSON(w, http.StatusOK, scopes)
}

// handleTeamList 返回指定 scope（query 参数 scope）的全部团队。
func (s *Server) handleTeamList(w http.ResponseWriter, r *http.Request) {
	if s.opt.Teams == nil {
		writeError(w, http.StatusNotFound, "Agent 团队功能未启用")
		return
	}
	teams, err := s.opt.Teams.TeamList(r.URL.Query().Get("scope"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if teams == nil {
		teams = []plugininfo.TeamInfo{}
	}
	writeJSON(w, http.StatusOK, teams)
}

// handleTeamCreate 新增一个团队。
func (s *Server) handleTeamCreate(w http.ResponseWriter, r *http.Request) {
	if s.opt.Teams == nil {
		writeError(w, http.StatusNotFound, "Agent 团队功能未启用")
		return
	}
	var req plugininfo.TeamUpsert
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.opt.Teams.TeamCreate(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	oplog.Record(oplog.CategoryTeam, "team_create", "面板创建团队 "+req.Scope+"/"+req.Name)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleTeamUpdate 替换一个团队的说明与成员。
func (s *Server) handleTeamUpdate(w http.ResponseWriter, r *http.Request) {
	if s.opt.Teams == nil {
		writeError(w, http.StatusNotFound, "Agent 团队功能未启用")
		return
	}
	var req plugininfo.TeamUpsert
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.opt.Teams.TeamUpdate(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	oplog.Record(oplog.CategoryTeam, "team_update", "面板更新团队 "+req.Scope+"/"+req.Name)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleTeamDelete 删除一个团队（query 参数 scope 与 name）。
func (s *Server) handleTeamDelete(w http.ResponseWriter, r *http.Request) {
	if s.opt.Teams == nil {
		writeError(w, http.StatusNotFound, "Agent 团队功能未启用")
		return
	}
	q := r.URL.Query()
	if err := s.opt.Teams.TeamDelete(q.Get("scope"), q.Get("name")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	oplog.Record(oplog.CategoryTeam, "team_delete", "面板删除团队 "+q.Get("scope")+"/"+q.Get("name"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- knowledge handlers（AI 知识库管理） ----

// handleKnowledgeScopes 返回已有知识库的作用域列表及文档条数（功能未启用时返回空数组）。
func (s *Server) handleKnowledgeScopes(w http.ResponseWriter, _ *http.Request) {
	if s.opt.Knowledge == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	scopes := s.opt.Knowledge.KnowledgeScopes()
	if scopes == nil {
		scopes = []plugininfo.KnowledgeScopeInfo{}
	}
	writeJSON(w, http.StatusOK, scopes)
}

// handleKnowledgeList 返回指定 scope（query 参数 scope）的全部文档。
func (s *Server) handleKnowledgeList(w http.ResponseWriter, r *http.Request) {
	if s.opt.Knowledge == nil {
		writeError(w, http.StatusNotFound, "知识库功能未启用")
		return
	}
	docs, err := s.opt.Knowledge.KnowledgeList(r.URL.Query().Get("scope"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if docs == nil {
		docs = []plugininfo.KnowledgeDocInfo{}
	}
	writeJSON(w, http.StatusOK, docs)
}

// handleKnowledgeCreate 新增一条知识库文档。
func (s *Server) handleKnowledgeCreate(w http.ResponseWriter, r *http.Request) {
	if s.opt.Knowledge == nil {
		writeError(w, http.StatusNotFound, "知识库功能未启用")
		return
	}
	var req plugininfo.KnowledgeDocUpsert
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	id, err := s.opt.Knowledge.KnowledgeCreate(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	oplog.Record(oplog.CategoryKnowledge, "knowledge_create", "面板新增知识库文档 "+req.Scope+"/"+id+"（"+req.Title+"）")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

// handleKnowledgeUpdate 按 ID 更新一条知识库文档。
func (s *Server) handleKnowledgeUpdate(w http.ResponseWriter, r *http.Request) {
	if s.opt.Knowledge == nil {
		writeError(w, http.StatusNotFound, "知识库功能未启用")
		return
	}
	var req plugininfo.KnowledgeDocUpsert
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.opt.Knowledge.KnowledgeUpdate(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	oplog.Record(oplog.CategoryKnowledge, "knowledge_update", "面板更新知识库文档 "+req.Scope+"/"+req.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleKnowledgeDelete 按 ID 删除一条知识库文档（query 参数 scope 与 id）。
func (s *Server) handleKnowledgeDelete(w http.ResponseWriter, r *http.Request) {
	if s.opt.Knowledge == nil {
		writeError(w, http.StatusNotFound, "知识库功能未启用")
		return
	}
	q := r.URL.Query()
	if err := s.opt.Knowledge.KnowledgeDelete(q.Get("scope"), q.Get("id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	oplog.Record(oplog.CategoryKnowledge, "knowledge_delete", "面板删除知识库文档 "+q.Get("scope")+"/"+q.Get("id"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleKnowledgeBatchDelete 批量删除多篇知识库文档
// （body: {"scope":"global","ids":["a","b"]}）。
func (s *Server) handleKnowledgeBatchDelete(w http.ResponseWriter, r *http.Request) {
	if s.opt.Knowledge == nil {
		writeError(w, http.StatusNotFound, "知识库功能未启用")
		return
	}
	var req batchDeleteRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if strings.TrimSpace(req.Scope) == "" {
		writeError(w, http.StatusBadRequest, "scope 不能为空")
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "ids 不能为空")
		return
	}
	deleted, err := deleteKnowledgeDocs(s.opt.Knowledge, req.Scope, req.IDs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	oplog.Record(oplog.CategoryKnowledge, "knowledge_delete",
		fmt.Sprintf("面板批量删除知识库文档 %s/%d 篇", req.Scope, deleted))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": deleted})
}

// deleteKnowledgeDocs 批量删除知识库文档：数据源实现 KnowledgeBatchDeleteSource
// 时一次删除，否则逐条调用 KnowledgeDelete 回退（兼容只实现基础接口的插件）。
func deleteKnowledgeDocs(src KnowledgeBaseSource, scope string, ids []string) (int, error) {
	if batch, ok := src.(KnowledgeBatchDeleteSource); ok {
		return batch.KnowledgeDeleteMany(scope, ids)
	}
	return deleteEach(ids, func(id string) error { return src.KnowledgeDelete(scope, id) })
}

// handleRestart 自重启 Bot：立即响应请求，后台走优雅重启（以相同命令行参数
// 重启进程）。配置修改随之生效；面板会话持久化在数据库中，重启后无需重新登录。
//
// 默认等待正在处理的消息 / AI 请求 / 后台任务结束（上限由
// bot.restart_wait_timeout_sec 控制），期间面板可查看进行中的任务并强制重启；
// 请求体 {"force": true} 表示立即强制重启。
func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Force bool `json:"force"`
	}
	_ = readJSON(r, &req) // 请求体可省略

	if req.Force {
		oplog.Record(oplog.CategorySystem, "restart", "面板强制重启 Bot，IP: "+clientIP(r))
		st := sysrestart.ForceRestart(s.opt.Logger)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "forced": true, "status": st})
		return
	}
	st := sysrestart.RequestRestart(s.opt.Logger, sysrestart.RestartOptions{
		Source: "panel",
		Reason: "面板重启",
	})
	oplog.Record(oplog.CategorySystem, "restart",
		fmt.Sprintf("面板请求重启 Bot（等待 %d 个进行中的任务完成），IP: %s", st.Busy, clientIP(r)))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pending": st.Pending, "busy": st.Busy, "status": st})
}

// handleRestartCancel 取消等待中的重启请求，进程继续运行。
func (s *Server) handleRestartCancel(w http.ResponseWriter, r *http.Request) {
	st, canceled := sysrestart.CancelRestart(s.opt.Logger)
	if canceled {
		oplog.Record(oplog.CategorySystem, "restart", "面板取消重启等待，IP: "+clientIP(r))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "canceled": canceled, "status": st})
}

// handleRestartStatus 返回重启等待状态与进行中任务快照（面板轮询）。
// 即使没有等待中的重启，也返回当前进行中的任务数，供总览页展示。
func (s *Server) handleRestartStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, sysrestart.RestartState())
}
