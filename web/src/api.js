import { reactive } from 'vue'

export const auth = reactive({
  loggedIn: false,
  checked: false,
  setupRequired: false,
  notice: '',
  // 消息日志图片优先由浏览器直连平台 CDN（服务端下发，默认开启）
  mediaDirect: true,
})

async function request(path, options = {}) {
  const resp = await fetch(path, {
    headers: { 'Content-Type': 'application/json' },
    credentials: 'same-origin',
    ...options,
  })
  const data = await resp.json().catch(() => ({}))
  if (resp.status === 401) {
    auth.loggedIn = false
    // 优先展示服务端返回的具体错误（如登录时的「密码错误」），而非笼统的会话过期
    throw new Error(data.error || '未登录或会话已过期')
  }
  if (!resp.ok) {
    throw new Error(data.error || `请求失败 (${resp.status})`)
  }
  return data
}

// 把参数对象拼成查询串，空值跳过
function qs(params = {}) {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== '') q.set(k, v)
  }
  const s = q.toString()
  return s ? '?' + s : ''
}

// 下载接口返回的文件（登录态失效时抛错；文件名优先取 Content-Disposition）
async function download(path, fallbackName) {  const resp = await fetch(path, { credentials: 'same-origin' })
  if (resp.status === 401) {
    auth.loggedIn = false
    throw new Error('未登录或会话已过期')
  }
  if (!resp.ok) {
    const data = await resp.json().catch(() => ({}))
    throw new Error(data.error || `请求失败 (${resp.status})`)
  }
  const blob = await resp.blob()
  let filename = fallbackName
  const cd = resp.headers.get('Content-Disposition')
  const m = cd && cd.match(/filename="?([^";]+)"?/)
  if (m) filename = m[1]
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

// 消息日志媒体的访问地址：
// - http(s) 走面板代理（/api/msglogs/media），避免 CDN 防盗链 / CORS / 混合内容
//   问题，并支持附件下载；
// - ref 为 { entry, index, attempt }：带上日志 ID 与媒体下标后，代理在原地址
//   失效（QQ 的 rkey 约 2 小时过期）时会先向平台续期再重试；url 为空时直接
//   向平台申请（用于记录时就没拿到直链的文件）；attempt 用于重试时绕过浏览器
//   对失败地址的缓存；
// - data: / blob: 直接交给浏览器。
export function msgMediaUrl(url, name = '', download = false, ref = null) {
  const hasRef = !!(ref && ref.entry)
  if (!url && !hasRef) return ''
  if (url && /^(?:data|blob):/i.test(url)) return url
  const q = new URLSearchParams()
  if (url) q.set('url', url)
  if (name) q.set('name', name)
  if (download) q.set('download', '1')
  if (hasRef) {
    q.set('entry', String(ref.entry))
    if (ref.index !== undefined && ref.index !== null) q.set('index', String(ref.index))
    if (ref.attempt) q.set('t', String(ref.attempt))
  }
  return `/api/msglogs/media?${q.toString()}`
}

// 消息图片能否让浏览器直连平台 CDN：只接受 http(s)，且面板是 HTTPS 时只能用
// https 地址（否则会被浏览器当作混合内容拦掉）。data: / blob: 由调用方直接
// 使用，不需要经过这里。
export function canDirectMsgMedia(url) {
  if (!url || /^(?:data|blob):/i.test(url)) return false
  if (!/^https?:\/\//i.test(url)) return false
  if (typeof location !== 'undefined' && location.protocol === 'https:' && !/^https:/i.test(url)) {
    return false
  }
  return true
}

// 过期媒体的续签直链：面板 302 到平台刚签发的 CDN 地址，图片由浏览器直接
// 下载，面板只承担这次重定向。ref 为 { entry, index, attempt }。
export function msgMediaLinkUrl(ref) {
  if (!ref || !ref.entry) return ''
  const q = new URLSearchParams()
  q.set('entry', String(ref.entry))
  if (ref.index !== undefined && ref.index !== null) q.set('index', String(ref.index))
  if (ref.attempt) q.set('t', String(ref.attempt))
  return `/api/msglogs/media/link?${q.toString()}`
}

export const api = {
  async checkLogin() {
    try {
      const me = await request('/api/me')
      auth.loggedIn = true
      auth.setupRequired = me.setup_required === true
      auth.mediaDirect = me.media_direct !== false
    } catch {
      auth.loggedIn = false
    } finally {
      auth.checked = true
    }
  },
  async login(password) {
    await request('/api/login', { method: 'POST', body: JSON.stringify({ password }) })
    auth.loggedIn = true
    // 登录后拉取 setup 状态
    try {
      const me = await request('/api/me')
      auth.setupRequired = me.setup_required === true
      auth.mediaDirect = me.media_direct !== false
    } catch { /* 忽略 */ }
  },
  completeSetup: () => request('/api/setup/complete', { method: 'POST' }),
  async logout() {
    await request('/api/logout', { method: 'POST' })
    auth.loggedIn = false
  },
  changePassword: (new_password) =>
    request('/api/password', { method: 'PUT', body: JSON.stringify({ new_password }) }),

  getSchema: () => request('/api/config/schema'),
  getConfig: () => request('/api/config'),
  // 导出完整配置为 JSON 文件下载（含敏感字段真实值，需妥善保管）
  exportConfig: () => download('/api/config/export', 'aniabot-config.json'),

  saveConfig: (updates) =>
    request('/api/config', { method: 'PUT', body: JSON.stringify(updates) }),

  // 配置预设：保存当前配置为快照，一键切换
  getPresets: () => request('/api/config/presets'),
  savePreset: (name) =>
    request('/api/config/presets', { method: 'POST', body: JSON.stringify({ name }) }),
  applyPreset: (name) =>
    request(`/api/config/presets/${encodeURIComponent(name)}/apply`, { method: 'POST' }),
  deletePreset: (name) =>
    request(`/api/config/presets/${encodeURIComponent(name)}`, { method: 'DELETE' }),

  getFile: (name) => request(`/api/files/${name}`),
  saveFile: (name, content) =>
    request(`/api/files/${name}`, { method: 'PUT', body: JSON.stringify({ content }) }),

  // 扫码登录（如微信 iLink bot）：sources 为支持的平台列表，start 返回二维码 data URL，
  // status 轮询登录状态（idle/pending/scaned/need_verify/connected/failed），verify 提交配对码
  getQRLoginSources: () => request('/api/qrlogin/sources'),
  startQRLogin: (platform) => request(`/api/qrlogin/${encodeURIComponent(platform)}/start`, { method: 'POST' }),
  getQRLoginStatus: (platform) => request(`/api/qrlogin/${encodeURIComponent(platform)}/status`),
  submitQRLoginVerify: (platform, code) =>
    request(`/api/qrlogin/${encodeURIComponent(platform)}/verify`, { method: 'POST', body: JSON.stringify({ code }) }),

  getStatus: () => request('/api/status'),
  getHost: () => request('/api/host'),
  getPlugins: () => request('/api/plugins'),
  // 通讯录：支持群/好友列表的平台适配器列表 [{adapter, platform}]
  getContactSources: () => request('/api/contact/sources'),
  // 指定适配器的群列表或好友列表：kind 为 groups / friends
  getContacts: (adapter, kind = 'groups') =>
    request(`/api/contacts${qs({ adapter, kind })}`),
  // 聚合全部平台的群/好友名称映射：{ "g:<群ID>": 群名, "f:<用户ID>": 备注或昵称 }
  // 供记忆/团队等页面把 scope 显示为名称；单个平台失败静默跳过（回退显示 ID）
  async getContactNameMap() {
    const map = {}
    let sources = []
    try {
      sources = await request('/api/contact/sources')
    } catch {
      return map
    }
    for (const s of sources || []) {
      try {
        const groups = await api.getContacts(s.adapter, 'groups')
        for (const g of groups || []) {
          if (!g.group_name) continue
          const key = String(g.group_id || '')
          if (!key) continue
          map[`g:${key}`] = g.group_name
          // 未带平台前缀的裸数字（演示数据 / 老接口）同时登记 qq: 变体，
          // 与会话键 g:qq:<id> 对齐
          if (/^\d+$/.test(key)) map[`g:qq:${key}`] = g.group_name
        }
      } catch { /* 适配器未连接时忽略 */ }
      try {
        const friends = await api.getContacts(s.adapter, 'friends')
        for (const f of friends || []) {
          const name = f.remark || f.nickname
          if (!name) continue
          const key = String(f.user_id || '')
          if (!key) continue
          map[`f:${key}`] = name
          if (/^\d+$/.test(key)) map[`f:qq:${key}`] = name
        }
      } catch { /* 适配器未连接时忽略 */ }
    }
    return map
  },
  // 消息日志分页查询：{ limit, before, session, after }（均可选），返回 { items, has_more }
  getMsgLogs: (params = {}) => request(`/api/msglogs${qs(params)}`),
  // 消息日志会话摘要：{ items: [{ key, kind, group_id, user_id, last_text, ... }] }
  getMsgLogSessions: () => request('/api/msglogs/sessions'),
  // 删除单条消息日志（面板右键「删除消息」）：只删面板留存记录，不撤回平台原消息
  deleteMsgLog: (id) => request(`/api/msglogs${qs({ id })}`, { method: 'DELETE' }),
  // 删除整个会话的消息日志（面板右键会话「删除会话记录」），返回 { ok, session, removed }
  deleteMsgLogSession: (session) => request(`/api/msglogs${qs({ session })}`, { method: 'DELETE' }),
  // 定时任务执行日志分页查询：{ target_type, target_id, task_id, status, start, end, keyword, limit, before }（均可选）
  // 列表只含轻量摘要（标题/状态/token/时间等），触发内容 / 工具调用 / 回复点击行时再取
  getTaskLogs: (params = {}) => request(`/api/tasklogs${qs(params)}`),
  // 单条定时任务执行日志的完整详情（触发内容 / 工具调用 / 回复）：日志不存在时抛错
  getTaskLogDetail: (id) => request(`/api/tasklogs/${encodeURIComponent(id)}`),
  // 按当前筛选条件导出定时任务执行日志（JSON 文件下载）
  exportTaskLogs: (params = {}) => download(`/api/tasklogs/export${qs(params)}`, 'tasklogs.json'),
  // 清除当前筛选条件下的执行日志（无筛选时清空全部），返回 { ok, removed }
  clearTaskLogs: (params = {}) => request(`/api/tasklogs${qs(params)}`, { method: 'DELETE' }),
  // Query 日志分页查询：{ kind, chat_type, target_id, sender, keyword, task_id, start, end, limit, before }（均可选）
  // 列表只含轻量摘要（状态/耗时/token 等），工具调用明细与最终回复点击行时再取
  getQueryLogs: (params = {}) => request(`/api/querylogs${qs(params)}`),
  // 单条 Query 日志的完整详情（工具调用明细 / 最终回复 / 错误）：日志不存在时抛错
  getQueryLogDetail: (id) => request(`/api/querylogs/${encodeURIComponent(id)}`),
  // 按当前筛选条件导出 Query 日志（JSON 文件下载）
  exportQueryLogs: (params = {}) => download(`/api/querylogs/export${qs(params)}`, 'querylogs.json'),
  // 清除当前筛选条件下的 Query 日志（无筛选时清空全部），返回 { ok, removed }
  clearQueryLogs: (params = {}) => request(`/api/querylogs${qs(params)}`, { method: 'DELETE' }),
  // 控制台日志分页查询：{ limit, before }（均可选），返回 { items, has_more }
  getConsoleLogs: (params = {}) => request(`/api/consolelogs${qs(params)}`),
  // 操作日志分页查询：{ category, start, end, keyword, limit, before }（均可选），返回 { items, has_more }
  getOpLogs: (params = {}) => request(`/api/oplogs${qs(params)}`),
  getClocks: () => request('/api/clocks'),
  // 后台任务注册表（子代理 / 交接 / 工作流 / 团队运行等）：limit 为最近条数（默认 100，最大 500）
  // 列表只含轻量字段（标题/状态/会话/token/时间），任务指令 / 结果 / 工具步骤点击行时再取
  getAgentTasks: (limit = 100) => request(`/api/agent-tasks?limit=${limit}`),
  // 单个后台任务的完整详情（任务指令 / 结果 / 错误 / Meta 工具步骤）：任务不存在时抛错
  getAgentTaskDetail: (id) => request(`/api/agent-tasks/${encodeURIComponent(id)}`),
  // 按当前筛选条件导出后台任务日志（JSON 文件下载，含完整任务指令 / 结果 / 工具步骤）
  exportAgentTasks: (params = {}) => download(`/api/agent-tasks/export${qs(params)}`, 'agent-tasks.json'),
  // 清除当前筛选条件下**已结束**的后台任务日志（运行中/排队中的任务保留），返回 { ok, removed }
  clearAgentTasks: (params = {}) => request(`/api/agent-tasks${qs(params)}`, { method: 'DELETE' }),
  // 当前处于 active 阶段的长任务目标（跨回合自动续跑的会话目标）
  getAgentGoals: () => request('/api/agent-goals'),
  // token 消耗监控指标：{ summary, today, daily[] }，含缓存命中率
  getTokenStats: () => request('/api/tokenstats'),
  // AI API 余额：{ enabled, value, error, updated_at, cached, ttl }；refresh=true 强制刷新服务端缓存
  getBalance: (refresh = false) => request('/api/balance' + (refresh ? '?refresh=1' : '')),
  // token 多维详细统计：{ range, summary, today, by_source, by_chat_type, by_status, top_targets[], hourly[](24h分来源), daily[](窗口内分来源), iterations, avg_iterations }
  // params.range 时间维度：today / yesterday / 7d / 30d / month / all（默认 all）/ custom（需配合 start、end=YYYY-MM-DD，跨度 1~62 天）
  getTokenStatsDetail: (params = {}) => request(`/api/tokenstats/detail${qs(params)}`),
  // 每日配额汇总：{ date, global_used, global_limit, global_remaining, global_reached, sessions[] }
  getQuota: () => request('/api/quota'),
  // 清零配额：scope 为 g:会话ID / f:用户ID（如 g:fs:oc_xxx）/ all
  resetQuota: (scope) => request('/api/quota/reset', { method: 'POST', body: JSON.stringify({ scope }) }),
  createClock: (task) =>
    request('/api/clocks', { method: 'POST', body: JSON.stringify(task) }),
  updateClock: (id, fields) =>
    request(`/api/clocks/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(fields) }),
  deleteClock: (id) =>
    request(`/api/clocks/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // 试聊室：在面板内直接与 AI 对话（复用完整对话管线，回复只回显面板、不发送到任何平台）
  // 可选目标：通用试聊 + 各平台通讯录里的群/好友（绑定后继承该会话的提示词覆盖、记忆、知识库等）
  getChatConsoleTargets: () => request('/api/chatconsole/targets'),
  getChatConsoleSessions: () => request('/api/chatconsole/sessions'),
  createChatConsoleSession: (payload) =>
    request('/api/chatconsole/sessions', { method: 'POST', body: JSON.stringify(payload) }),
  deleteChatConsoleSession: (id) =>
    request(`/api/chatconsole/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  clearChatConsoleSession: (id) =>
    request(`/api/chatconsole/sessions/${encodeURIComponent(id)}/clear`, { method: 'POST' }),
  // 增量拉取消息：after 为已拿到的最大 seq（服务器总会重发最后一条，用于刷新流式文本）
  getChatConsoleMessages: (id, after = 0) =>
    request(`/api/chatconsole/sessions/${encodeURIComponent(id)}/messages?after=${after}`),
  sendChatConsoleMessage: (id, text) =>
    request(`/api/chatconsole/sessions/${encodeURIComponent(id)}/send`, {
      method: 'POST',
      body: JSON.stringify({ text }),
    }),
  stopChatConsole: (id) =>
    request(`/api/chatconsole/sessions/${encodeURIComponent(id)}/stop`, { method: 'POST' }),

  // 上下文管理：按会话查看 AI 实际持有的完整上下文（系统提示词 / 消息历史 / 工具定义），
  // 支持清空（保留会话本身）、删除会话与导出（单个或多个）。
  getContexts: () => request('/api/contexts'),
  getContextDetail: (key) => request(`/api/contexts/detail${qs({ key })}`),
  // 导出完整上下文：keys 为空表示导出全部会话（JSON 文件下载）
  exportContexts: (keys = []) =>
    download(`/api/contexts/export${keys.length ? qs({ keys: keys.join(',') }) : ''}`, 'aniabot-contexts.json'),
  // 清空上下文：all=true 清空全部会话；terminate=true 先终止该会话正在执行的请求
  clearContexts: (keys, all, terminate) =>
    request('/api/contexts/clear', { method: 'POST', body: JSON.stringify({ keys, all, terminate }) }),
  // 删除单个会话（上下文 + 会话级目标与运行态）；terminate 同上
  deleteContext: (key, terminate = false) =>
    request(`/api/contexts${qs({ key, terminate: terminate ? 1 : undefined })}`, { method: 'DELETE' }),

  getSkills: () => request('/api/skills'),
  getSkillDetail: (name) => request(`/api/skills/${encodeURIComponent(name)}`),
  // 上传 skill（zip 压缩包，multipart 表单，不走 JSON 请求封装）
  async uploadSkill(file) {
    const fd = new FormData()
    fd.append('file', file)
    const resp = await fetch('/api/skills', {
      method: 'POST',
      body: fd,
      credentials: 'same-origin',
    })
    if (resp.status === 401) {
      auth.loggedIn = false
      throw new Error('未登录或会话已过期')
    }
    const data = await resp.json().catch(() => ({}))
    if (!resp.ok) {
      throw new Error(data.error || `请求失败 (${resp.status})`)
    }
    return data
  },
  deleteSkill: (name) =>
    request(`/api/skills/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  // 启用/禁用外置 skill（内置 skill 不可禁用）
  setSkillEnabled: (name, enabled) =>
    request(`/api/skills/${encodeURIComponent(name)}/toggle`, {
      method: 'POST',
      body: JSON.stringify({ enabled }),
    }),

  getMemoryScopes: () => request('/api/memory/scopes'),
  getMemories: (scope) => request(`/api/memory/list?scope=${encodeURIComponent(scope)}`),
  createMemory: (entry) =>
    request('/api/memory', { method: 'POST', body: JSON.stringify(entry) }),
  updateMemory: (entry) =>
    request('/api/memory', { method: 'PUT', body: JSON.stringify(entry) }),
  deleteMemory: (scope, id) =>
    request(`/api/memory?scope=${encodeURIComponent(scope)}&id=${encodeURIComponent(id)}`, { method: 'DELETE' }),
  // 多选删除：一次删除同一 scope 下的多条记忆，返回实际删除条数
  deleteMemories: (scope, ids) =>
    request('/api/memory/batch-delete', { method: 'POST', body: JSON.stringify({ scope, ids }) }),

  getTeamScopes: () => request('/api/team/scopes'),
  getTeams: (scope) => request(`/api/team/list?scope=${encodeURIComponent(scope)}`),
  getTeamRoles: () => request('/api/team/roles'),
  createTeam: (team) =>
    request('/api/team', { method: 'POST', body: JSON.stringify(team) }),
  updateTeam: (team) =>
    request('/api/team', { method: 'PUT', body: JSON.stringify(team) }),
  deleteTeam: (scope, name) =>
    request(`/api/team?scope=${encodeURIComponent(scope)}&name=${encodeURIComponent(name)}`, { method: 'DELETE' }),

  getKnowledgeScopes: () => request('/api/knowledge/scopes'),
  getKnowledgeDocs: (scope) => request(`/api/knowledge/list?scope=${encodeURIComponent(scope)}`),
  createKnowledge: (entry) =>
    request('/api/knowledge', { method: 'POST', body: JSON.stringify(entry) }),
  updateKnowledge: (entry) =>
    request('/api/knowledge', { method: 'PUT', body: JSON.stringify(entry) }),
  deleteKnowledge: (scope, id) =>
    request(`/api/knowledge?scope=${encodeURIComponent(scope)}&id=${encodeURIComponent(id)}`, { method: 'DELETE' }),
  // 多选删除：一次删除同一 scope 下的多篇文档，返回实际删除条数
  deleteKnowledgeDocs: (scope, ids) =>
    request('/api/knowledge/batch-delete', { method: 'POST', body: JSON.stringify({ scope, ids }) }),

  // 重启 Bot：force=false 时先等待进行中的消息 / AI 请求完成（超时自动强制重启），
  // force=true 立即强制重启
  restart: (force = false) => request('/api/restart', { method: 'POST', body: JSON.stringify({ force }) }),
  // 取消等待中的重启，Bot 继续运行
  cancelRestart: () => request('/api/restart/cancel', { method: 'POST' }),
  // 重启等待状态 + 进行中任务快照（面板轮询；boot 变化说明进程已重启）
  getRestartStatus: () => request('/api/restart/status'),

  // 插件市场
  getMarketplaceInfo: () => request('/api/marketplace/info'),
  getMarketplacePlugins: (refresh = false) => request('/api/marketplace/plugins' + (refresh ? '?refresh=1' : '')),
  getMarketplaceDetail: (id) => request(`/api/marketplace/plugins/${encodeURIComponent(id)}`),
  installMarketplacePlugin: (id, commit = '') => request('/api/marketplace/install', { method: 'POST', body: JSON.stringify({ id, commit }) }),
  uninstallMarketplacePlugin: (id) => request('/api/marketplace/uninstall', { method: 'POST', body: JSON.stringify({ id }) }),
  // 批量安装/升级/卸载：一次编译、一次重启（install/uninstall 数组，可只传其一）
  batchMarketplacePlugins: (install, uninstall) =>
    request('/api/marketplace/batch', { method: 'POST', body: JSON.stringify({ install, uninstall }) }),
  rollbackMarketplace: () => request('/api/marketplace/rollback', { method: 'POST' }),
  getMarketplaceStatus: () => request('/api/marketplace/status'),
  startMarketplaceOAuth: () => request('/api/marketplace/oauth/start', { method: 'POST' }),
  getMarketplaceOAuthStatus: () => request('/api/marketplace/oauth/status'),
  cancelMarketplaceOAuth: () => request('/api/marketplace/oauth/cancel', { method: 'POST' }),
  getUpdateInfo: () => request('/api/update/info'),
  startUpdate: () => request('/api/update/start', { method: 'POST' }),
  getUpdateStatus: () => request('/api/update/status'),
  // 轮询等待 Bot 重启完成（会话持久化在数据库中，重启后仍有效）
  async waitUntilUp(timeoutMs = 60000) {
    const deadline = Date.now() + timeoutMs
    while (Date.now() < deadline) {
      try {
        const resp = await fetch('/api/me', { credentials: 'same-origin' })
        if (resp.ok) return true
      } catch { /* 服务尚未恢复 */ }
      await new Promise((r) => setTimeout(r, 1500))
    }
    return false
  },
}
