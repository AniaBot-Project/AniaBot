// 演示模式 API 路由表与可变状态
// 静态数据来自 seed/*.json，动态数据由 synthetic.js 生成；
// 增删改会真实修改内存状态，刷新页面后恢复初始演示数据。

import me from './seed/me.json'
import seedStatus from './seed/status.json'
import seedHost from './seed/host.json'
import plugins from './seed/plugins.json'
import configSchema from './seed/config_schema.json'
import seedConfig from './seed/config.json'
import seedFiles from './seed/files_mcp.json'
import seedPrompt from './seed/files_prompt.json'
import contactSources from './seed/contact_sources.json'
import seedMemoryScopes from './seed/memory_scopes.json'
import seedMemoryList from './seed/memory_list.json'
import teamRoles from './seed/team_roles.json'
import seedTeamScopes from './seed/team_scopes.json'
import seedTeamList from './seed/team_list.json'
import seedKnowledgeScopes from './seed/knowledge_scopes.json'
import seedKnowledgeList from './seed/knowledge_list.json'
import seedClocks from './seed/clocks.json'
import seedBalance from './seed/balance.json'
import seedMarketInfo from './seed/marketplace_info.json'
import seedMarketPlugins from './seed/marketplace_plugins.json'
import seedUpdateInfo from './seed/update_info.json'
import seedOpLogs from './seed/oplogs.json'
import seedConsoleLogs from './seed/consolelogs.json'
import seedQrSources from './seed/qrlogin_sources.json'

import {
  toLocalIso, dateStr, buildMsgLogs, buildQueryLogs, buildTaskLogs,
  nextConsoleLine, buildTokenStats, buildTokenStatsDetail, buildQuota,
  buildContacts, buildSkills, buildSkillDetail, createHostSim,
} from './synthetic.js'

// 时间基准：把抓取时刻整体平移到"现在"

const CAPTURE_MS = Date.parse('2026-10-08T15:35:00+08:00')
const SHIFT_MS = Date.now() - CAPTURE_MS
const SHIFT_DAYS = Math.round(SHIFT_MS / 86400000)
const pad = (n, w = 2) => String(n).padStart(w, '0')

function shiftIso(v) {
  const t = Date.parse(v)
  if (Number.isNaN(t) || t < Date.parse('2001-01-02T00:00:00Z')) return v // 跳过零值时间
  return toLocalIso(new Date(t + SHIFT_MS))
}
function shiftDay(v) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(v)
  if (!m) return v
  const d = new Date(+m[1], +m[2] - 1, +m[3] + SHIFT_DAYS)
  return dateStr(d)
}
const ISO_KEYS = new Set(['time', 'created_at', 'updated_at', 'finished_at', 'trigger_time', 'last_run_at', 'next_run_at', 'started_at'])
function rebase(value, key) {
  if (Array.isArray(value)) return value.map((x) => rebase(x))
  if (value && typeof value === 'object') {
    const out = {}
    for (const [k, v] of Object.entries(value)) {
      if (k === 'index_synced_at' && typeof v === 'number') out[k] = v + Math.floor(SHIFT_MS / 1000)
      else out[k] = rebase(v, k)
    }
    return out
  }
  if (typeof value === 'string') {
    if (ISO_KEYS.has(key) && value.includes('T')) return shiftIso(value)
    if (key === 'date' && /^\d{4}-\d{2}-\d{2}$/.test(value)) return shiftDay(value)
  }
  return value
}

// 状态

const now0 = Date.now()
const bootAt = now0 - (2 * 3600 + 42 * 60) * 1000 // 演示：Bot 已运行 2 小时 42 分

// 后台任务注册表演示数据（时间戳为 unix 秒，与 /api/agent-tasks 返回一致）。
// 普通回合不再写入任务表，真实接口也不会返回历史 turn 行。
function buildAgentTasks(nowSec) {
  const t = (delta) => nowSec - delta
  return [
    { id: 't-m5x19k-8a1d', session_key: 'g:qq:123456', kind: 'subagent', status: 'running', title: '检索并整理 Vue 3 组合式 API 的迁移要点', prompt: '检索 Vue 3 组合式 API 的迁移要点，整理成一份可直接粘贴到项目文档的清单，重点覆盖 ref / reactive、生命周期、props / emits 与 provide / inject。', result: '', error: '', stop_reason: '', meta: '{"tools":3}', tokens: 1820, created_at: t(120), started_at: t(118), updated_at: t(8), finished_at: 0 },
    { id: 't-m5x18c-2b7e', session_key: 'f:qq:10000', kind: 'handoff', status: 'waiting', title: '后台运行测试套件并等待结果', result: '', error: '', stop_reason: '', meta: '{"waiting":"team_member"}', tokens: 640, created_at: t(300), started_at: t(298), updated_at: t(20), finished_at: 0 },
    { id: 't-m5x0ta-9c4b', session_key: 'g:qq:123456', kind: 'subagent', status: 'completed', title: '总结群聊近 100 条消息的讨论主题', prompt: '读取本群最近 100 条消息，总结讨论主题与结论，标注参与人数较多的话题。', result: '近 100 条消息主要围绕：1. 周末活动安排（约 40%）；2. 新版面板的截图与主题色讨论（约 35%）；3. 代码问题排查（约 25%）。\n活动安排集中在周六下午，有 6 人报名。', error: '', stop_reason: 'completed', meta: '{"tools":4,"iterations":6}', tokens: 5321, created_at: t(900), started_at: t(898), updated_at: t(700), finished_at: t(702) },
    { id: 't-m5x0aa-1e6f', session_key: 'f:qq:10000', kind: 'workflow', status: 'failed', title: '多步骤迁移与构建校验', result: '', error: '步骤 build 失败：vite build failed（详见 tool-output 日志）', stop_reason: 'error', meta: '{"steps":3,"done":2}', tokens: 0, created_at: t(1800), started_at: t(1799), updated_at: t(1730), finished_at: t(1731) },
    { id: 't-m5wzta-4d2a', session_key: 'g:qq:123456', kind: 'team_run', status: 'completed', title: '并行调研三个技术方案', prompt: '并行调研三个候选技术方案（成本、维护成本、社区活跃度），最后汇总成对比结论。', result: '三个方案已汇总：A 方案成本最低…', error: '', stop_reason: 'completed', meta: '{"members":[{"name":"researcher","status":"completed","tokens":2400,"duration_ms":42000},{"name":"writer","status":"completed","tokens":1800,"duration_ms":28000}]}', tokens: 4210, created_at: t(5400), started_at: t(5398), updated_at: t(3600), finished_at: t(3601) },
    { id: 't-m5wz8s-7b3c', session_key: 'g:qq:123456', kind: 'team_member', parent_id: 't-m5wzta-4d2a', status: 'completed', title: '整理方案对比表的输出', prompt: '整理方案对比表的输出\n\n把调研结果整理成 Markdown 对比表，包含成本、上手难度与风险。', result: '对比表已生成。', error: '', stop_reason: 'completed', meta: '{"iterations":3,"tool_calls":[{"name":"write_file","arguments":"对比表.md","result":"已写入","duration_ms":1200}]}', tokens: 1800, created_at: t(5390), started_at: t(5388), updated_at: t(5000), finished_at: t(5001) },
    { id: 't-m5wy2m-6c0d', session_key: 'f:qq:10000', kind: 'handoff', status: 'interrupted', title: '交接：继续整理周报数据', result: '', error: '', stop_reason: 'aborted', meta: '{}', tokens: 0, created_at: t(9000), started_at: 0, updated_at: t(8200), finished_at: 0 },
  ]
}
const agentGoals = [
  { session_key: 'g:qq:123456', objective: '把项目的构建流程迁移到 Vite 5，修复全部构建警告并跑通 CI', phase: 'active', rounds_started: 2, max_rounds: 64, blocked_code: '', blocked_message: '', updated_at: Math.floor(now0 / 1000) - 600 },
]

// 「上下文管理」演示数据：会话摘要 + 完整上下文快照（system 分段 / 消息 / 工具定义）。
// chars 与 token 估算口径与后端一致（约 2 字符折 1 token，图片按固定值计）。
const runeLen = (s) => [...(s || '')].length
const estTok = (n) => Math.floor(n / 2)

function contextSection(key, title, content) {
  const chars = runeLen(content)
  return { key, title, content, chars, est_tokens: estTok(chars) }
}

function contextTool(name, description, parameters) {
  const params = JSON.stringify(parameters)
  const chars = runeLen(name) + runeLen(description) + params.length
  return { name, description, parameters: params, chars, est_tokens: estTok(chars) }
}

function contextMessage(role, text, extra = {}) {
  let chars = runeLen(text) + runeLen(extra.reasoning || '')
  for (const tc of extra.tool_calls || []) chars += runeLen(tc.name) + runeLen(tc.arguments)
  return { role, text, chars, est_tokens: estTok(chars) + (extra.images || 0) * 1000, ...extra }
}

function finalizeContextDetail(d) {
  d.system_chars = d.system.reduce((a, s) => a + s.chars, 0)
  d.system_tokens = d.system.reduce((a, s) => a + s.est_tokens, 0)
  d.history_chars = d.messages.reduce((a, m) => a + m.chars, 0)
  d.history_tokens = d.messages.reduce((a, m) => a + m.est_tokens, 0)
  d.tools_chars = d.tools.reduce((a, t) => a + t.chars, 0)
  d.tools_tokens = d.tools.reduce((a, t) => a + t.est_tokens, 0)
  d.total_chars = d.system_chars + d.history_chars + d.tools_chars
  d.total_tokens = d.system_tokens + d.history_tokens + d.tools_tokens
  return d
}

function buildContextFixtures(nowSec) {
  const t = (delta) => nowSec - delta

  const prompt =
    '你是一个运行在即时通讯平台上的 AniaBot 助手，在群聊和私聊中帮用户解决实际问题。回答要准确、简洁、自然，不堆砌术语，不要长篇大论，也不要复述工具说明。\n\n' +
    '## 一般处理流程\n1. 先理解用户意图。上下文不清、指代不明或涉及过去的事时，先调用历史消息工具查看最近消息，再用 memory_search / kb_search 找已有背景；仍不足再问用户。\n' +
    '2. 按“最小必要”原则选择工具：能直接回答的不查，能读不写，能一次完成的不反复调用。\n' +
    '3. 工具结果不等于最终回复。拿到结果后提炼成用户能看懂的回答。\n' +
    '4. 用户意图不明确时，先问一句简短问题，不要擅自执行删除、修改、重启等有副作用操作。'
  const skills =
    '- web：联网搜索与网页抓取（需要 bash 工具与搜索服务商 API Key）\n' +
    '- aniabot：本 Bot 自身的使用手册（面板页面、配置键、聊天指令）'
  const scene =
    '\n\n【长期记忆】你拥有跨会话的长期记忆能力：对话中得知的用户称呼/偏好/重要信息、群里的约定或值得记住的事件，应主动调用 memory_save 保存……\n\n' +
    '【知识库】你拥有知识库检索能力：遇到需要查资料、或用户询问知识库中应有文档的问题时，先调用 kb_search 检索……\n\n' +
    '【任务编排与时间预算】\n1. 判断任务规模：预计需要 3 步以上工具调用、超过 1 分钟时，直接调用 subagent_run 委派给子代理后台执行。\n' +
    '2. 委派后不要等待、不要轮询。\n3. 多个互相独立的子任务，必须放在同一条回复里并行启动。\n\n' +
    '【消息拆分】需要把回复拆成多条消息时，用单独一行 ||| 作为分隔符（代码块内不生效）。一次建议不超过 3 条……\n\n' +
    '【@ 指引】需要 @ 某位群成员时，直接写占位符 [at:id:用户ID]，发送时会解析为真实的 @……\n\n' +
    '【当前对话场景】\n你正在一个群聊中与多位成员对话，会话 ID：qq:123456，群名：AniaBot 交流群，成员 486 人\n' +
    '用户消息以 [nickname:昵称 id:用户ID] 开头，id 即该发言者在当前平台的用户 ID。'

  const tools = [
    contextTool('time', '获取当前时间（含日期与星期），回答依赖当前时间的问题时使用', {
      type: 'object', properties: {}, required: [],
    }),
    contextTool('qq_get_msg_history', '读取当前群聊的历史消息，可按 user_id 只看某个群成员的发言', {
      type: 'object',
      properties: {
        count: { type: 'integer', description: '拉取条数，默认 30' },
        user_id: { type: 'string', description: '只看该用户的消息' },
      },
      required: [],
    }),
    contextTool('load_images', '按图片哈希加载消息中的图片（消息里以 [图片 <hash> url:<url>] 标识）', {
      type: 'object',
      properties: { hashes: { type: 'array', items: { type: 'string' }, description: '需要查看的图片哈希' } },
      required: ['hashes'],
    }),
    contextTool('memory_search', '检索当前会话的长期记忆', {
      type: 'object', properties: { query: { type: 'string', description: '检索关键词' } }, required: ['query'],
    }),
    contextTool('memory_save', '保存一条值得长期记住的事实', {
      type: 'object', properties: { content: { type: 'string', description: '完整自洽的一句话事实' } }, required: ['content'],
    }),
    contextTool('todo_write', '创建或更新当前会话的任务清单（全量替换，传空数组清空）', {
      type: 'object',
      properties: {
        todos: {
          type: 'array',
          items: {
            type: 'object',
            properties: {
              content: { type: 'string', description: '任务内容' },
              status: { type: 'string', enum: ['pending', 'in_progress', 'completed'] },
            },
            required: ['content', 'status'],
          },
        },
      },
      required: ['todos'],
    }),
    contextTool('subagent_run', '把自包含的子任务委派给后台子代理执行，立即返回', {
      type: 'object',
      properties: {
        task: { type: 'string', description: '任务描述，必须自包含' },
        name: { type: 'string', description: '子代理名称（小写字母开头，可含数字与连字符）' },
      },
      required: ['task'],
    }),
  ]

  const messagesA = [
    contextMessage('user', '[nickname:管理员 id:qq:10000] 帮我看看最近群里都在聊什么，顺便整理成三条要点'),
    contextMessage('assistant', '我先把最近的消息拉出来看看。', {
      tool_calls: [{ name: 'qq_get_msg_history', arguments: '{"count":100}' }],
    }),
    contextMessage('tool', '{"messages":[{"nickname":"K","text":"周末有人去爬山吗"},{"nickname":"Neko","text":"新版面板的截图我发群里了"},{"nickname":"Momo","text":"构建又挂了，谁帮忙看下"}]}'),
    contextMessage('assistant', '近 100 条消息主要围绕三件事：\n1. 周末活动安排（约 40%），爬山报名 6 人；\n2. 新版面板截图与主题色讨论（约 35%）；\n3. 构建失败排查（约 25%）。', {
      reasoning: '三条要点已经能从工具结果里概括出来，不需要再调用工具。',
    }),
  ]

  const messagesB = [
    contextMessage('user', '[nickname:同事-K id:qq:10004] 帮我把这句英文润色一下：the build is broke'),
    contextMessage('assistant', 'The build is broken.'),
  ]

  const messagesC = [
    contextMessage('user', '以下是之前的对话摘要：用户要求把项目的构建流程迁移到 Vite 5，已确认使用 pnpm，剩余工作是修复 3 条构建警告并跑通 CI。'),
  ]

  const detailA = finalizeContextDetail({
    key: 'g:qq:123456', kind: 'group', target: 'qq:123456',
    message_count: messagesA.length, created_at: t(86400), updated_at: t(120),
    resident: true, busy: false, stage: '', pending: 0, subagents: 0, last_active: t(120), plan_mode: false,
    source: 'live',
    system: [
      contextSection('prompt', '静态提示词（含会话 Prompt 覆盖）', prompt),
      contextSection('skills', '可用技能（available_skills）', skills),
      contextSection('scene', '场景描述与编排指引', scene),
    ],
    messages: messagesA,
    tools,
    todo: [
      { content: '整理群聊近 100 条消息的三条要点', status: 'completed' },
      { content: '把要点发到群里并 @ 提问者', status: 'in_progress' },
    ],
    session_token: '8f3c1d02a7b94e61',
    last_prompt_tokens: 24160,
    max_context_tokens: 128000,
    hint: '实时上下文：系统提示词、消息窗口与工具定义取自驻留内存的会话对象。',
  })

  const detailB = finalizeContextDetail({
    key: 'f:qq:10004', kind: 'friend', target: 'qq:10004',
    message_count: messagesB.length, created_at: t(7200), updated_at: t(8),
    resident: true, busy: true, stage: '等待模型回复', pending: 1, subagents: 0, last_active: t(8), plan_mode: false,
    source: 'persisted',
    system: [
      contextSection('prompt', '静态提示词（含会话 Prompt 覆盖）', prompt),
      contextSection('skills', '可用技能（available_skills）', skills),
      contextSection('scene', '场景描述与编排指引', '\n\n【长期记忆】你拥有跨会话的长期记忆能力……\n\n【消息拆分】需要把回复拆成多条消息时，用单独一行 ||| 作为分隔符……\n\n【当前对话场景】\n你正在与一位用户私聊，对方 ID：qq:10004'),
    ],
    messages: messagesB,
    tools: [],
    todo: [],
    session_token: '1a94b7e0ccd34f28',
    last_prompt_tokens: 0,
    max_context_tokens: 128000,
    hint: '会话正在执行请求，本轮消息窗口不可读：这里展示持久化快照，本轮新增内容与工具定义会在回合结束后可见；系统提示词按当前配置重建。',
  })

  const detailC = finalizeContextDetail({
    key: 'g:qq:7891011', kind: 'group', target: 'qq:7891011',
    message_count: messagesC.length, created_at: t(604800), updated_at: t(86400 * 2),
    resident: false, busy: false, stage: '', pending: 0, subagents: 0, last_active: 0, plan_mode: true,
    source: 'persisted',
    system: [
      contextSection('prompt', '静态提示词（含会话 Prompt 覆盖）', prompt),
      contextSection('scene', '场景描述与编排指引', '\n\n【任务编排与时间预算】……\n\n【消息拆分】需要把回复拆成多条消息时，用单独一行 ||| 作为分隔符……\n\n【当前对话场景】\n你正在一个群聊中与多位成员对话，会话 ID：qq:7891011'),
    ],
    messages: messagesC,
    tools: [],
    todo: [],
    session_token: '5d02ab7f91e64c03',
    last_prompt_tokens: 3120,
    max_context_tokens: 128000,
    hint: '会话未驻留内存（进程重启或闲置回收）：历史来自持久化存储，系统提示词按当前配置重建；工具定义需会话驻留后可见（任意一条消息即可重建会话）。',
  })

  return [
    { session: detailA, detail: detailA },
    { session: detailB, detail: detailB },
    { session: detailC, detail: detailC },
  ]
}


const state = {
  config: { ...rebase(seedConfig) },
  presets: [{
    name: '初始配置',
    created_at: toLocalIso(new Date(now0 - 3600_000)),
    updated_at: toLocalIso(new Date(now0 - 3600_000)),
    key_count: Object.keys(seedConfig).length,
  }],
  files: {
    mcp: seedFiles.content,
    prompt: seedPrompt.content,
    hooks: '',
    commands: '',
  },
  clocks: rebase(seedClocks).map((c) => ({
    ...c,
    // 抓取值平移后会偏离 cron 周期，按当前时间重新推算下次触发
    next_run_at: c.enabled ? nextCronRun(c.cron) : '0001-01-01T00:00:00Z',
  })),
  memories: [
    ...rebase(seedMemoryList).map((x) => ({ ...x, scope: 'g:qq:123456' })),
    { scope: 'f:qq:10000', id: 'dcfdf676', user_id: 'qq:10000', content: '管理员正在学习 Go 和 Vue，相关话题可以聊得更技术化', tags: ['背景'], created_at: toLocalIso(new Date(now0 - 5400_000)) },
  ],
  teams: [
    ...rebase(seedTeamList).map((x) => ({ ...x, scope: 'g:qq:123456' })),
    { scope: 'f:qq:10000', name: 'research', desc: '资料检索与整理', members: [{ name: 'searcher' }], created_at: toLocalIso(new Date(now0 - 5400_000)) },
  ],
  knowledge: rebase(seedKnowledgeList).map((x) => ({ ...x, scope: 'g:qq:123456' })),
  skillDisabled: new Set(),
  opLogs: rebase(seedOpLogs.items),
  consoleLogs: rebase(seedConsoleLogs.items),
  msgLogs: buildMsgLogs(now0),
  queryLogs: buildQueryLogs(now0),
  taskLogs: buildTaskLogs(now0),
  agentTasks: buildAgentTasks(Math.floor(now0 / 1000)),
  agentGoals,
  contexts: buildContextFixtures(Math.floor(now0 / 1000)),
  // 演示：预置 3 个已安装的市场插件（rss 为旧版本 → 显示可更新）
  installed: {},
  marketJob: null,
  quotaResetAt: 0,
  updated: false,
}

// 跨"重启"状态：安装插件/更新完成后前端会整页刷新（等同 Bot 重启），
// 这些状态需要与真实后端一样在重启后保留，故持久化到 sessionStorage
function loadPersisted() {
  try { return JSON.parse(sessionStorage.getItem('ania-demo-persist') || '{}') } catch { return {} }
}
function savePersisted() {
  try {
    sessionStorage.setItem('ania-demo-persist', JSON.stringify({ installed: state.installed, updated: state.updated }))
  } catch { /* 隐私模式等场景下不可用，忽略 */ }
}
{
  const saved = loadPersisted()
  if (saved.installed) {
    state.installed = saved.installed
    state.updated = !!saved.updated
  } else {
    for (const p of seedMarketPlugins.plugins) {
      if (['antiwithdrawal', 'checkin', 'rss'].includes(p.id)) {
        const older = p.version.replace(/(\d+)$/, (m) => String(Math.max(0, +m - 1)))
        state.installed[p.id] = p.id === 'rss' ? older : p.version
      }
    }
    savePersisted()
  }
}

const hostSnapshot = createHostSim(seedHost)
const hexId = () => Math.floor(Math.random() * 0xffffffff).toString(16).padStart(8, '0')
const b36Max = state.opLogs.reduce((a, x) => Math.max(a, parseInt(x.id, 36) || 0), 0)
let opSeq = b36Max
let consoleSeq = state.consoleLogs.reduce((a, x) => Math.max(a, x.id || 0), 0)

function addOpLog(category, action, detail) {
  state.opLogs.unshift({
    id: (++opSeq).toString(36),
    time: toLocalIso(new Date()),
    category, action, detail,
  })
  if (state.opLogs.length > 500) state.opLogs.length = 500
}

// 控制台日志定时追加
setInterval(() => {
  state.consoleLogs.unshift(nextConsoleLine(Date.now(), ++consoleSeq))
  if (state.consoleLogs.length > 300) state.consoleLogs.length = 300
}, 18_000)

// 消息日志会话键（与后端 msglog.Entry.SessionKey 一致）
function msgLogSessionKey(log) {
  if (log.type === 'group' || (log.type === 'notice' && log.group_id)) return 'g:' + log.group_id
  if (log.type === 'friend' || (log.type === 'notice' && log.user_id)) return 'f:' + log.user_id
  return 'n:system'
}

// 会话摘要（与后端 msglog.Session 字段对齐）
function buildMsgLogSessions() {
  const map = new Map()
  for (const log of state.msgLogs) {
    const key = msgLogSessionKey(log)
    let s = map.get(key)
    if (!s) {
      const kind = key.startsWith('g:') ? 'group' : key.startsWith('f:') ? 'friend' : 'system'
      s = {
        key, kind, count: 0, name: '', title: '',
        group_id: kind === 'group' ? key.slice(2) : '',
        user_id: kind === 'friend' ? key.slice(2) : '',
      }
      map.set(key, s)
    }
    s.count++
    if (!s.last_id) {
      s.last_id = log.id
      s.last_time = log.time
      s.last_text = String(log.text || '').slice(0, 160)
      s.last_type = log.type
      s.last_media = log.media && log.media[0] ? log.media[0].kind : ''
      s.title = log.title || ''
      s.last_self = !!log.self
      s.last_recv_id = 0
    }
    // 列表新在前：首次遇到的非 Bot 日志就是最近一条收到的消息（未读标记只看它）
    if (!log.self && !s.last_recv_id) s.last_recv_id = log.id
    if (!s.name && log.nickname && !log.self) s.name = log.nickname
    if (!s.title && log.title) s.title = log.title
  }
  return [...map.values()].sort((a, b) => b.last_id - a.last_id)
}

function paginateMsgLogs(c) {
  const limit = Math.min(200, Math.max(1, parseInt(c.query.get('limit') || '50', 10) || 50))
  const session = c.query.get('session')
  const before = parseInt(c.query.get('before') || '0', 10) || 0
  const after = parseInt(c.query.get('after') || '0', 10) || 0
  let list = state.msgLogs
  if (session) list = list.filter((x) => msgLogSessionKey(x) === session)
  if (before) list = list.filter((x) => x.id < before)
  if (after) list = list.filter((x) => x.id > after)
  const page = list.slice(0, limit)
  return { items: page, has_more: list.length > limit }
}

// 通用工具

function paginate(items, query, idOf, compare) {
  const limit = Math.min(200, Math.max(1, parseInt(query.get('limit') || '50', 10) || 50))
  const before = query.get('before')
  let list = items
  if (before) list = list.filter((x) => (compare ? compare(idOf(x), before) : idOf(x) < before))
  const page = list.slice(0, limit)
  return { items: page, has_more: list.length > limit }
}
const inRange = (timeStr, query) => {
  const start = query.get('start')
  const end = query.get('end')
  if (!start && !end) return true
  const t = Date.parse(timeStr)
  if (Number.isNaN(t)) return true
  if (start && t < Date.parse(start)) return false
  if (end && t > Date.parse(end) + 86400_000 - 1) return false
  return true
}
const hasKeyword = (item, kw) => !kw || JSON.stringify(item).toLowerCase().includes(kw.toLowerCase())

// Query 日志筛选（列表与导出共用）
function filterQueryLogs(c) {
  let list = state.queryLogs
  const chatType = c.query.get('chat_type')
  const targetId = c.query.get('target_id')
  const sender = c.query.get('sender')
  const kind = c.query.get('kind')
  const taskId = c.query.get('task_id')
  if (chatType) list = list.filter((x) => x.chat_type === chatType)
  if (targetId) list = list.filter((x) => x.target_id === targetId)
  if (sender) list = list.filter((x) => (x.senders || []).some((s) => String(s).includes(sender)))
  if (kind) list = list.filter((x) => (x.kind || 'chat') === kind)
  if (taskId) list = list.filter((x) => x.task_id === taskId)
  return list.filter((x) => inRange(x.time, c.query) && hasKeyword({ q: x.query, r: x.reply, e: x.error }, c.query.get('keyword')))
}

// 任务执行日志筛选（列表与导出共用）
function filterTaskLogs(c) {
  let list = state.taskLogs
  const f = (k, fn) => { const v = c.query.get(k); if (v) list = list.filter(fn(v)) }
  f('target_type', (v) => (x) => x.target_type === v)
  f('target_id', (v) => (x) => x.target_id === v)
  f('task_id', (v) => (x) => x.task_id === v)
  f('status', (v) => (x) => x.status === v)
  return list.filter((x) => inRange(x.trigger_time, c.query) && hasKeyword(x, c.query.get('keyword')))
}

// 后台任务日志筛选（导出/清除共用，列表不返回大字段）：与面板导出的后端筛选口径
// 一致，关键词不区分大小写匹配列表可见的标题 / 任务 ID / 会话键。
function filterAgentTasks(c) {
  let list = state.agentTasks.filter((x) => x.kind !== 'turn')
  const status = c.query.get('status')
  const kind = c.query.get('kind')
  const keyword = (c.query.get('keyword') || '').trim().toLowerCase()
  if (status) list = list.filter((x) => x.status === status)
  if (kind) list = list.filter((x) => x.kind === kind)
  if (keyword) {
    list = list.filter((x) =>
      [x.title, x.id, x.session_key].some((s) => (s || '').toLowerCase().includes(keyword)))
  }
  return list
}

// 列表只返回轻量字段（与真实接口一致）：任务指令 / 结果 / 错误 / Meta 由详情接口
// 按 ID 按需返回；错误只用 has_error 标记。
function leanAgentTask(x) {
  const { prompt, result, error, meta, ...rest } = x
  return { ...rest, has_error: Boolean(error) }
}

const scopeCounts = (entries) => {
  const map = new Map()
  for (const e of entries) {
    const scope = e.scope
    const kind = scope.startsWith('g:') ? 'group' : 'friend'
    const target = scope.slice(2)
    if (!map.has(scope)) map.set(scope, { scope, kind, target, count: 0 })
    map.get(scope).count++
  }
  return [...map.values()]
}

// 简易 5 段 cron 下次触发时间（支持 * 数字 区间 列表 步进）
function nextCronRun(cron, from = new Date()) {
  const fields = cron.trim().split(/\s+/)
  if (fields.length !== 5) return '0001-01-01T00:00:00Z'
  const expand = (f, lo, hi) => {
    const out = new Set()
    for (const part of f.split(',')) {
      const [range, step] = part.split('/')
      const st = step ? parseInt(step, 10) : 1
      let a = lo, b = hi
      if (range !== '*') {
        const m = /^(\d+)-(\d+)$/.exec(range)
        if (m) { a = +m[1]; b = +m[2] } else a = b = parseInt(range, 10)
      }
      for (let v = a; v <= b; v += (st || 1)) out.add(v)
    }
    return [...out]
  }
  const mins = expand(fields[0], 0, 59)
  const hours = expand(fields[1], 0, 23)
  const doms = expand(fields[2], 1, 31)
  const mons = expand(fields[3], 1, 12)
  const dows = expand(fields[4], 0, 6)
  if (!mins.length || !hours.length) return '0001-01-01T00:00:00Z'
  const d = new Date(from.getTime() + 60_000)
  d.setSeconds(0, 0)
  for (let day = 0; day < 400; day++) {
    if (!mons.includes(d.getMonth() + 1) || !doms.includes(d.getDate()) || !dows.includes(d.getDay())) {
      d.setDate(d.getDate() + 1)
      d.setHours(0, 0, 0, 0)
      continue
    }
    for (const h of hours) for (const m of mins) {
      const t = new Date(d.getFullYear(), d.getMonth(), d.getDate(), h, m)
      if (t > from) return toLocalIso(t)
    }
    d.setDate(d.getDate() + 1)
    d.setHours(0, 0, 0, 0)
  }
  return '0001-01-01T00:00:00Z'
}

function statusSnapshot() {
  return {
    ...seedStatus,
    started_at: toLocalIso(new Date(bootAt)),
    uptime_sec: Math.floor((Date.now() - bootAt) / 1000),
    goroutines: 42 + (Math.floor(Date.now() / 5000) % 7),
    busy_tasks: 0,
    restart_pending: false,
  }
}

// 演示模式没有真实进程重启：始终返回空闲状态
const demoRestartStatus = {
  boot: 'demo-boot',
  pid: 1,
  pending: false,
  source: '',
  reason: '',
  started_at: 0,
  timeout_sec: 0,
  remaining_sec: -1,
  forced: false,
  busy: 0,
  items: [],
}

function marketPluginsList() {
  return {
    plugins: seedMarketPlugins.plugins.map((p) => {
      const v = state.installed[p.id]
      if (!v) return { ...p, installed: false, update_available: false }
      return { ...p, installed: true, installed_version: v, installed_commit: 'e3a1c9f', update_available: v !== p.version }
    }),
  }
}
function marketInfo() {
  return { ...seedMarketInfo, installed: Object.keys(state.installed).length }
}
// 安装/卸载任务模拟：几秒内推进 拉取→编译→重启，完成后提交状态变更
function marketStatus() {
  const job = state.marketJob
  if (!job) return { running: false, restarting: false, action: '', plugin_id: '', phase: '', logs: [], error: '', errKind: '' }
  const t = (Date.now() - job.start) / 1000
  const timeline = [
    [0, '正在拉取插件源码…', `git clone --depth 1 AniaBot-Plugins/${job.plugin_id} (main)`],
    [1.6, '拉取完成，开始编译插件…', 'go build -buildmode=plugin ./plugins/*'],
    [4.0, '编译完成，复制到插件目录…', `cp -r ${job.plugin_id} ./data/plugins/`],
    [5.0, '正在重启 Bot…', '重启完成后插件生效'],
  ]
  const logs = timeline.filter(([at]) => t >= at).map(([, ...ls]) => ls.join(' '))
  let phase = t < 1.6 ? 'download' : t < 4.0 ? 'build' : t < 6.2 ? 'restart' : 'done'
  if (t >= 6.2 && !job.committed) {
    // 提交状态变更（只做一次）
    job.committed = true
    if (job.action === 'install' || job.action === 'batch') {
      for (const id of job.install) {
        const p = seedMarketPlugins.plugins.find((x) => x.id === id)
        state.installed[id] = p ? p.version : '1.0.0'
      }
      addOpLog('plugin', 'plugin_install', `面板安装市场插件: ${job.install.join(', ')}`)
    }
    if (job.action === 'uninstall' || job.action === 'batch') {
      for (const id of job.uninstall) delete state.installed[id]
      addOpLog('plugin', 'plugin_uninstall', `面板卸载市场插件: ${job.uninstall.join(', ')}`)
    }
    savePersisted()
  }
  if (t >= 20) {
    // done 保持约 14s 供前端轮询观察，之后再清除任务
    state.marketJob = null
    return { running: false, restarting: false, action: '', plugin_id: '', phase: '', logs: [], error: '', errKind: '' }
  }
  if (t >= 6.2) {
    return { running: false, restarting: false, action: job.action, plugin_id: job.plugin_id, phase: 'done', logs: [...logs, '操作完成'], error: '', errKind: '' }
  }
  return { running: true, restarting: phase === 'restart', action: job.action, plugin_id: job.plugin_id, phase, logs, error: '', errKind: '' }
}

// 路由表

// 试聊室（面板内对话测试）演示数据与状态
// 会话/转录由本地状态模拟：发送后 1.2s 生成一条假回复，停止按钮可中断等待中的回复。
const chatConsole = (() => {
  const now = Date.now()
  // 演示用的内联图片（真实部署里由插件以 data URI 回传）
  const demoImage = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(
    '<svg xmlns="http://www.w3.org/2000/svg" width="320" height="180">' +
    '<rect width="320" height="180" rx="16" fill="#e6f9f6"/>' +
    '<circle cx="58" cy="90" r="26" fill="#19c8b9"/>' +
    '<text x="58" y="97" text-anchor="middle" font-family="sans-serif" font-size="20" fill="#fff">规</text>' +
    '<text x="100" y="84" font-family="sans-serif" font-size="19" fill="#11a89b">群规提醒</text>' +
    '<text x="100" y="112" font-family="sans-serif" font-size="14" fill="#725d42">禁止广告 · 违者移出</text>' +
    '</svg>',
  )
  return {
    seq: 0,
    sessions: [
      {
        id: 'demo-tune', title: '群聊提示词调优',
        target_kind: 'group', target_id: 'qq:123456', target_name: 'AniaBot 交流群',
        created_at: toLocalIso(new Date(now - 5400_000)), updated_at: toLocalIso(new Date(now - 90_000)),
      },
      {
        id: 'demo-test', title: '通用试聊',
        target_kind: 'test', target_id: '', target_name: '通用试聊',
        created_at: toLocalIso(new Date(now - 1800_000)), updated_at: toLocalIso(new Date(now - 420_000)),
      },
    ],
    messages: {
      'demo-tune': [
        {
          seq: 1, role: 'user', status: 'ok', time: toLocalIso(new Date(now - 1500_000)),
          text: '帮我看下群里今天在聊什么，顺便总结一下大家在纠结什么',
        },
        {
          seq: 2, role: 'assistant', status: 'ok', time: toLocalIso(new Date(now - 1495_000)),
          duration_ms: 6400,
          text: '今天群里主要在聊 **MCP 服务器** 的配置，有三件事大家在反复确认：\n\n1. `mcp_json` 里 `transport` 到底填 `stdio` 还是 `http`\n2. Windows 下 Python 脚本的路径要写绝对路径\n3. 懒加载模式下工具什么时候才会出现在上下文里\n\n建议把这两条写进群公告，能省掉一半重复提问。',
          tool_calls_total: 1,
          tool_calls: [{
            name: 'qq_get_msg_history',
            arguments: '{"limit": 30}',
            result: '[nickname:阿饼 id:qq:10004]: mcp 那个 stdio 怎么配…\n[nickname:Neko id:qq:10007]: 我这边一直报找不到命令\n…（共 30 条）',
            duration_ms: 186,
          }],
          usage: { prompt_tokens: 3180, completion_tokens: 236, total_tokens: 3416, cached_tokens: 2048, iterations: 2 },
        },
        {
          seq: 3, role: 'user', status: 'ok', time: toLocalIso(new Date(now - 300_000)),
          text: '顺手把「禁止广告」记到本群知识库，再生成一张提醒图',
        },
        {
          seq: 4, role: 'assistant', status: 'ok', time: toLocalIso(new Date(now - 295_000)),
          duration_ms: 8200,
          text: '已写入本群知识库（`禁止广告`），并生成了一张提醒图：',
          tool_calls_total: 2,
          tool_calls: [
            { name: 'kb_add', arguments: '{"title":"群规：禁止广告","content":"本群禁止任何形式的广告与引流，违者移出。"}', result: '已保存（id: 8f21c3）', duration_ms: 24 },
            { name: 'send_image', arguments: '{"prompt":"群规提醒"}', result: '发送成功', duration_ms: 3100 },
          ],
          attachments: [{ kind: 'image', url: demoImage, size: 1360 }],
          usage: { prompt_tokens: 4210, completion_tokens: 188, total_tokens: 4398, cached_tokens: 3072, iterations: 3 },
        },
      ],
      'demo-test': [
        {
          seq: 1, role: 'user', status: 'ok', time: toLocalIso(new Date(now - 430_000)),
          text: '你好，写个 Go 的并发小例子，要求带超时控制',
        },
        {
          seq: 2, role: 'assistant', status: 'ok', time: toLocalIso(new Date(now - 425_000)),
          duration_ms: 4100,
          text: '用 `context.WithTimeout` + `select` 就够了：\n\n```go\nctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)\ndefer cancel()\n\nresult := make(chan string, 1)\ngo func() {\n\tresult <- doWork()\n}()\n\nselect {\ncase v := <-result:\n\tfmt.Println("done:", v)\ncase <-ctx.Done():\n\tfmt.Println("timeout:", ctx.Err())\n}\n```\n\n注意 `result` 用带缓冲的 channel，否则超时后那次写入会永久阻塞 goroutine。',
          tool_calls_total: 0,
          usage: { prompt_tokens: 96, completion_tokens: 268, total_tokens: 364, cached_tokens: 0, iterations: 1 },
        },
      ],
    },
    // 等待中的假回复定时器：id -> timer
    timers: {},
  }
})()

function chatConsoleSessionPublic(s) {
  const msgs = chatConsole.messages[s.id] || []
  return {
    ...s,
    count: msgs.length,
    busy: msgs.some((m) => m.status === 'running'),
  }
}

function chatConsoleNextSeq(id) {
  const msgs = chatConsole.messages[id] || (chatConsole.messages[id] = [])
  const max = msgs.reduce((a, m) => Math.max(a, m.seq), 0)
  return max + 1
}

// 假回复：1.2s 后写入 assistant 消息（演示中点击「停止」会取消该定时器）
function scheduleChatConsoleReply(id, seq, text) {
  const timers = chatConsole.timers[id] || (chatConsole.timers[id] = {})
  timers[seq] = setTimeout(() => {
    delete timers[seq]
    const msgs = chatConsole.messages[id] || []
    const m = msgs.find((x) => x.seq === seq)
    if (!m || m.status !== 'running') return
    m.status = 'ok'
    m.duration_ms = 1600
    m.text = text
    m.usage = { prompt_tokens: 1280, completion_tokens: 142, total_tokens: 1422, cached_tokens: 0, iterations: 1 }
    m.tool_calls_total = 1
    m.tool_calls = [{ name: 'time', arguments: '{}', result: toLocalIso(new Date()), duration_ms: 2 }]
    const s = chatConsole.sessions.find((x) => x.id === id)
    if (s) s.updated_at = toLocalIso(new Date())
  }, 1200)
}

function chatConsoleStop(id) {
  const timers = chatConsole.timers[id] || {}
  const msgs = chatConsole.messages[id] || []
  for (const [seq, timer] of Object.entries(timers)) {
    clearTimeout(timer)
    delete timers[seq]
    const m = msgs.find((x) => x.seq === Number(seq))
    if (m && m.status === 'running') {
      m.status = 'stopped'
      m.error = '已停止生成'
    }
  }
}

const routes = [
  // 认证
  { m: 'POST', re: /^\/api\/login$/, h: (c) => { addOpLog('auth', 'login', '面板登录成功，IP: 127.0.0.1'); return { ok: true } } },
  { m: 'POST', re: /^\/api\/logout$/, h: () => ({ ok: true }) },
  { m: 'GET', re: /^\/api\/me$/, h: () => me },
  { m: 'POST', re: /^\/api\/setup\/complete$/, h: () => ({ ok: true }) },
  { m: 'PUT', re: /^\/api\/password$/, h: () => ({ ok: true }) },

  // 配置
  { m: 'GET', re: /^\/api\/config\/schema$/, h: () => configSchema },
  { m: 'GET', re: /^\/api\/config$/, h: () => state.config },
  { m: 'GET', re: /^\/api\/config\/export$/, h: () => ({ status: 200, body: JSON.stringify(state.config, null, 2), headers: { 'Content-Disposition': `attachment; filename="aniabot-config-${Math.floor(Date.now() / 1000)}.json"` } }) },
  {
    m: 'PUT', re: /^\/api\/config$/, h: (c) => {
      const updates = c.body || {}
      const keys = Object.keys(updates).filter((k) => updates[k] !== '********')
      for (const [k, v] of Object.entries(updates)) {
        if (v === null) delete state.config[k]
        else if (v !== '********') state.config[k] = v
      }
      if (keys.length) addOpLog('config', 'config_update', `面板更新配置（${keys.length} 项）: ${keys.join(', ')}`)
      return { ok: true, need_restart: true }
    },
  },
  { m: 'GET', re: /^\/api\/config\/presets$/, h: () => state.presets },
  {
    m: 'POST', re: /^\/api\/config\/presets$/, h: (c) => {
      const name = (c.body && c.body.name) || '未命名'
      state.presets.unshift({ name, created_at: toLocalIso(new Date()), updated_at: toLocalIso(new Date()), key_count: Object.keys(state.config).length })
      addOpLog('config', 'preset_save', `面板保存配置预设: ${name}`)
      return { ok: true }
    },
  },
  {
    m: 'POST', re: /^\/api\/config\/presets\/([^/]+)\/apply$/, h: (c) => {
      addOpLog('config', 'preset_apply', `面板应用配置预设: ${decodeURIComponent(c.params[0])}`)
      return { ok: true, keys: Object.keys(state.config).length, need_restart: true }
    },
  },
  {
    m: 'DELETE', re: /^\/api\/config\/presets\/([^/]+)$/, h: (c) => {
      const name = decodeURIComponent(c.params[0])
      state.presets = state.presets.filter((p) => p.name !== name)
      return { ok: true }
    },
  },
  {
    m: 'PUT', re: /^\/api\/files\/(mcp|prompt|hooks|commands)$/, h: (c) => {
      const name = c.params[0]
      const content = (c.body && c.body.content) || ''
      if (content && content.trim()) {
        try { JSON.parse(content) } catch { return { status: 400, body: { error: '内容不是合法的 JSON' } } }
      }
      state.files[name] = content
      addOpLog('config', 'file_update', `面板修改扩展配置文件: ${name}`)
      return { ok: true, need_restart: name === 'mcp' }
    },
  },

  {
    m: 'GET', re: /^\/api\/agent-tasks$/, h: (c) => {
      const raw = parseInt(c.query.get('limit') || '100', 10)
      const limit = Math.max(1, Math.min(500, Number.isFinite(raw) ? raw : 100))
      return state.agentTasks.filter((x) => x.kind !== 'turn').slice(0, limit).map(leanAgentTask)
    },
  },
  {
    m: 'GET', re: /^\/api\/agent-tasks\/export$/, h: (c) => {
      const items = filterAgentTasks(c)
      return { exported_at: new Date().toISOString(), total: items.length, items }
    },
  },
  {
    // 单任务详情（任务指令 / 结果 / 错误 / Meta）：列表只有轻量字段，点开行时再取
    m: 'GET', re: /^\/api\/agent-tasks\/([^/]+)$/, h: (c) => {
      const id = decodeURIComponent(c.params[0])
      const hit = state.agentTasks.find((x) => x.id === id && x.kind !== 'turn')
      if (!hit) return { status: 404, body: { error: '任务不存在或已过保留期' } }
      return hit
    },
  },
  {
    m: 'DELETE', re: /^\/api\/agent-tasks$/, h: (c) => {
      // 与真实后端一致：只清除已结束的任务，运行中/排队中的任务保留
      const finished = new Set(['completed', 'failed', 'timeout', 'cancelled', 'interrupted'])
      const drop = new Set(filterAgentTasks(c).filter((x) => finished.has(x.status)).map((x) => x.id))
      const before = state.agentTasks.length
      state.agentTasks = state.agentTasks.filter((x) => !drop.has(x.id))
      const removed = before - state.agentTasks.length
      addOpLog('system', 'agent_task_clear', `面板清除后台任务日志 ${removed} 条`)
      return { ok: true, removed }
    },
  },
  { m: 'GET', re: /^\/api\/agent-goals$/, h: () => state.agentGoals },

  // 状态 / 系统
  { m: 'GET', re: /^\/api\/status$/, h: statusSnapshot },
  { m: 'GET', re: /^\/api\/host$/, h: () => hostSnapshot() },
  { m: 'GET', re: /^\/api\/plugins$/, h: () => plugins },
  { m: 'GET', re: /^\/api\/balance$/, h: () => ({ ...rebase(seedBalance), updated_at: toLocalIso(new Date(Date.now() - 120_000)) }) },
  { m: 'POST', re: /^\/api\/restart$/, h: () => { addOpLog('system', 'restart', '面板请求重启 Bot，IP: 127.0.0.1'); return { ok: true, pending: false, busy: 0, status: demoRestartStatus } } },
  { m: 'POST', re: /^\/api\/restart\/cancel$/, h: () => ({ ok: true, canceled: false, status: demoRestartStatus }) },
  { m: 'GET', re: /^\/api\/restart\/status$/, h: () => demoRestartStatus },

  // 通讯录
  { m: 'GET', re: /^\/api\/contact\/sources$/, h: () => contactSources },
  { m: 'GET', re: /^\/api\/contacts$/, h: (c) => buildContacts(c.query.get('kind') || 'groups') },

  // 日志（分页 + 过滤）
  { m: 'GET', re: /^\/api\/msglogs$/, h: (c) => paginateMsgLogs(c) },
  { m: 'GET', re: /^\/api\/msglogs\/sessions$/, h: () => ({ items: buildMsgLogSessions() }) },
  {
    m: 'GET', re: /^\/api\/msglogs\/media$/, h: (c) => {
      const url = c.query.get('url')
      if (!url) return { status: 400, body: { error: '缺少 url 参数' } }
      // 演示模式没有后端代理，直接跳转到原始地址（data: URL 由浏览器直接加载）
      return { redirect: url }
    },
  },
  {
    m: 'GET', re: /^\/api\/consolelogs$/, h: (c) => paginate(state.consoleLogs, c.query, (x) => x.id),
  },
  {
    m: 'GET', re: /^\/api\/oplogs$/, h: (c) => {
      const category = c.query.get('category')
      let list = state.opLogs
      if (category) list = list.filter((x) => x.category === category)
      list = list.filter((x) => inRange(x.time, c.query) && hasKeyword(x, c.query.get('keyword')))
      return paginate(list, c.query, (x) => x.id, (a, b) => parseInt(a, 36) < parseInt(b, 36))
    },
  },
  {
    m: 'GET', re: /^\/api\/querylogs$/, h: (c) => paginate(filterQueryLogs(c), c.query, (x) => x.id),
  },
  {
    m: 'GET', re: /^\/api\/querylogs\/export$/, h: (c) => {
      const items = filterQueryLogs(c)
      return { exported_at: new Date().toISOString(), total: items.length, items }
    },
  },
  {
    // 单条日志详情：列表只下发摘要，点击行时按 ID 现取完整记录
    m: 'GET', re: /^\/api\/querylogs\/([^/]+)$/, h: (c) => {
      const id = decodeURIComponent(c.params[0])
      return state.queryLogs.find((x) => x.id === id) || { status: 404, body: { error: '日志不存在或已被清除' } }
    },
  },
  {
    m: 'DELETE', re: /^\/api\/querylogs$/, h: (c) => {
      const drop = new Set(filterQueryLogs(c).map((x) => x.id))
      const before = state.queryLogs.length
      state.queryLogs = state.queryLogs.filter((x) => !drop.has(x.id))
      addOpLog('system', 'query_log_clear', `面板清除 Query 日志 ${before - state.queryLogs.length} 条`)
      return { ok: true, removed: before - state.queryLogs.length }
    },
  },
  {
    m: 'GET', re: /^\/api\/tasklogs$/, h: (c) => paginate(filterTaskLogs(c), c.query, (x) => x.id),
  },
  {
    m: 'GET', re: /^\/api\/tasklogs\/export$/, h: (c) => {
      const items = filterTaskLogs(c)
      return { exported_at: new Date().toISOString(), total: items.length, items }
    },
  },
  {
    // 单条执行日志详情：列表只下发摘要，点击行时按 ID 现取完整记录
    m: 'GET', re: /^\/api\/tasklogs\/([^/]+)$/, h: (c) => {
      const id = decodeURIComponent(c.params[0])
      return state.taskLogs.find((x) => x.id === id) || { status: 404, body: { error: '日志不存在或已被清除' } }
    },
  },
  {
    m: 'DELETE', re: /^\/api\/tasklogs$/, h: (c) => {
      const drop = new Set(filterTaskLogs(c).map((x) => x.id))
      const before = state.taskLogs.length
      state.taskLogs = state.taskLogs.filter((x) => !drop.has(x.id))
      addOpLog('system', 'task_log_clear', `面板清除定时任务执行日志 ${before - state.taskLogs.length} 条`)
      return { ok: true, removed: before - state.taskLogs.length }
    },
  },

  // 定时任务
  { m: 'GET', re: /^\/api\/clocks$/, h: () => state.clocks },
  {
    m: 'POST', re: /^\/api\/clocks$/, h: (c) => {
      const b = c.body || {}
      if (!/^\S+\s+\S+\s+\S+\s+\S+\s+\S+$/.test(b.cron || '')) return { status: 400, body: { error: 'cron 表达式无效: 需要 5 个字段' } }
      const id = String(state.clocks.reduce((a, x) => Math.max(a, parseInt(x.id, 10) || 0), 0) + 1)
      state.clocks.unshift({
        id, title: b.title || '未命名任务', content: b.content || '', note: b.note || '',
        cron: b.cron, target_type: b.target_type || 'group', target_id: b.target_id || '',
        enabled: b.enabled !== false, run_once: !!b.run_once, timeout_sec: b.timeout_sec || 120,
        created_by: b.created_by || 'user', creator: 'panel', updater: '',
        created_at: toLocalIso(new Date()),
        last_run_at: '0001-01-01T00:00:00Z',
        next_run_at: b.enabled !== false ? nextCronRun(b.cron) : '0001-01-01T00:00:00Z',
      })
      addOpLog('clock', 'clock_create', `面板创建定时任务 ${id}（${b.title}）`)
      return { ok: true, id }
    },
  },
  {
    m: 'PUT', re: /^\/api\/clocks\/([^/]+)$/, h: (c) => {
      const id = decodeURIComponent(c.params[0])
      const task = state.clocks.find((x) => x.id === id)
      if (!task) return { status: 404, body: { error: '任务不存在' } }
      const b = c.body || {}
      for (const k of ['title', 'content', 'note', 'cron', 'target_type', 'target_id', 'timeout_sec', 'enabled', 'run_once', 'created_by']) {
        if (b[k] !== undefined && b[k] !== null) task[k] = b[k]
      }
      task.updater = 'panel'
      if (b.cron !== undefined || b.enabled !== undefined) task.next_run_at = task.enabled ? nextCronRun(task.cron) : '0001-01-01T00:00:00Z'
      addOpLog('clock', 'clock_update', `面板修改定时任务 ${id}（${task.title}）`)
      return { ok: true }
    },
  },
  {
    m: 'DELETE', re: /^\/api\/clocks\/([^/]+)$/, h: (c) => {
      const id = decodeURIComponent(c.params[0])
      const task = state.clocks.find((x) => x.id === id)
      state.clocks = state.clocks.filter((x) => x.id !== id)
      addOpLog('clock', 'clock_delete', `面板删除定时任务 ${id}（${task ? task.title : ''}）`)
      return { ok: true }
    },
  },

  // Token 统计 / 配额
  { m: 'GET', re: /^\/api\/tokenstats$/, h: () => buildTokenStats(Date.now()) },
  {
    m: 'GET', re: /^\/api\/tokenstats\/detail$/, h: (c) =>
      buildTokenStatsDetail(c.query.get('range') || 'all', Date.now(), c.query.get('start'), c.query.get('end')),
  },
  { m: 'GET', re: /^\/api\/quota$/, h: () => buildQuota(Date.now()) },
  {
    m: 'POST', re: /^\/api\/quota\/reset$/, h: (c) => {
      addOpLog('quota', 'quota_reset', `面板清零配额 ${(c.body && c.body.scope) || 'all'}`)
      state.quotaResetAt = Date.now()
      return { ok: true }
    },
  },

  // 技能
  { m: 'GET', re: /^\/api\/skills$/, h: () => buildSkills(state.skillDisabled) },
  { m: 'GET', re: /^\/api\/skills\/([^/]+)$/, h: (c) => buildSkillDetail(decodeURIComponent(c.params[0]), state.skillDisabled) || { status: 404, body: { error: '技能不存在' } } },
  { m: 'POST', re: /^\/api\/skills$/, h: () => ({ ok: true }) },
  {
    m: 'POST', re: /^\/api\/skills\/([^/]+)\/toggle$/, h: (c) => {
      const name = decodeURIComponent(c.params[0])
      const builtin = ['web', 'aniabot'].includes(name)
      if (builtin) return { status: 400, body: { error: '内置 skill 不能禁用' } }
      const enabled = !!(c.body && c.body.enabled)
      if (enabled) state.skillDisabled.delete(name)
      else state.skillDisabled.add(name)
      addOpLog('skill', 'skill_toggle', `面板${enabled ? '启用' : '禁用'} skill: ${name}`)
      return { ok: true }
    },
  },
  { m: 'DELETE', re: /^\/api\/skills\/([^/]+)$/, h: (c) => { state.skillDisabled.delete(decodeURIComponent(c.params[0])); return { ok: true } } },

  // 记忆
  { m: 'GET', re: /^\/api\/memory\/scopes$/, h: () => scopeCounts(state.memories) },
  {
    m: 'GET', re: /^\/api\/memory\/list$/, h: (c) => {
      const scope = c.query.get('scope') || ''
      return state.memories.filter((x) => x.scope === scope).map(({ scope: _s, ...rest }) => rest)
    },
  },
  {
    m: 'POST', re: /^\/api\/memory$/, h: (c) => {
      const b = c.body || {}
      const entry = { scope: b.scope, id: hexId(), user_id: b.user_id || '', content: b.content || '', tags: b.tags || [], created_at: toLocalIso(new Date()) }
      if (!entry.user_id) delete entry.user_id
      state.memories.unshift(entry)
      addOpLog('memory', 'memory_create', `面板新增记忆 ${entry.scope}/${entry.id}`)
      return { ok: true, id: entry.id }
    },
  },
  {
    m: 'PUT', re: /^\/api\/memory$/, h: (c) => {
      const b = c.body || {}
      const entry = state.memories.find((x) => x.scope === b.scope && x.id === b.id)
      if (!entry) return { status: 404, body: { error: '记忆不存在' } }
      if (b.content !== undefined) entry.content = b.content
      if (b.tags !== undefined) entry.tags = b.tags
      if (b.user_id !== undefined) entry.user_id = b.user_id
      return { ok: true }
    },
  },
  {
    m: 'DELETE', re: /^\/api\/memory$/, h: (c) => {
      const scope = c.query.get('scope'), id = c.query.get('id')
      state.memories = state.memories.filter((x) => !(x.scope === scope && x.id === id))
      return { ok: true }
    },
  },
  {
    m: 'POST', re: /^\/api\/memory\/batch-delete$/, h: (c) => {
      const b = c.body || {}
      const ids = new Set(b.ids || [])
      const before = state.memories.length
      state.memories = state.memories.filter((x) => !(x.scope === b.scope && ids.has(x.id)))
      const deleted = before - state.memories.length
      addOpLog('memory', 'memory_delete', `面板批量删除记忆 ${b.scope}/${deleted} 条`)
      return { ok: true, deleted }
    },
  },

  // Agent 团队
  { m: 'GET', re: /^\/api\/team\/roles$/, h: () => teamRoles },
  { m: 'GET', re: /^\/api\/team\/scopes$/, h: () => scopeCounts(state.teams) },
  {
    m: 'GET', re: /^\/api\/team\/list$/, h: (c) => {
      const scope = c.query.get('scope') || ''
      return state.teams.filter((x) => x.scope === scope).map(({ scope: _s, ...rest }) => rest)
    },
  },
  {
    m: 'POST', re: /^\/api\/team$/, h: (c) => {
      const b = c.body || {}
      if (!/^[\w\u4e00-\u9fa5-]{1,20}$/.test(b.name || '')) return { status: 400, body: { error: '团队名只能包含中文/字母/数字/下划线/连字符，长度 1-20 字符' } }
      state.teams.unshift({ scope: b.scope, name: b.name, desc: b.desc || '', members: b.members || [], created_at: toLocalIso(new Date()) })
      addOpLog('team', 'team_create', `面板创建团队 ${b.scope}/${b.name}`)
      return { ok: true }
    },
  },
  {
    m: 'PUT', re: /^\/api\/team$/, h: (c) => {
      const b = c.body || {}
      const team = state.teams.find((x) => x.scope === b.scope && x.name === b.name)
      if (!team) return { status: 404, body: { error: '团队不存在' } }
      if (b.desc !== undefined) team.desc = b.desc
      if (b.members !== undefined) team.members = b.members
      return { ok: true }
    },
  },
  {
    m: 'DELETE', re: /^\/api\/team$/, h: (c) => {
      const scope = c.query.get('scope'), name = c.query.get('name')
      state.teams = state.teams.filter((x) => !(x.scope === scope && x.name === name))
      return { ok: true }
    },
  },

  // 知识库
  { m: 'GET', re: /^\/api\/knowledge\/scopes$/, h: () => scopeCounts(state.knowledge).map(({ target: _t, ...r }) => r) },
  {
    m: 'GET', re: /^\/api\/knowledge\/list$/, h: (c) => {
      const scope = c.query.get('scope') || ''
      return state.knowledge.filter((x) => x.scope === scope).map(({ scope: _s, ...rest }) => rest)
    },
  },
  {
    m: 'POST', re: /^\/api\/knowledge$/, h: (c) => {
      const b = c.body || {}
      const entry = { scope: b.scope, id: hexId(), title: b.title || '未命名', content: b.content || '', tags: b.tags || [], created_at: toLocalIso(new Date()) }
      state.knowledge.unshift(entry)
      addOpLog('knowledge', 'knowledge_create', `面板新增知识库文档 ${entry.scope}/${entry.id}（${entry.title}）`)
      return { ok: true, id: entry.id }
    },
  },
  {
    m: 'PUT', re: /^\/api\/knowledge$/, h: (c) => {
      const b = c.body || {}
      const entry = state.knowledge.find((x) => x.scope === b.scope && x.id === b.id)
      if (!entry) return { status: 404, body: { error: '文档不存在' } }
      for (const k of ['title', 'content', 'tags']) if (b[k] !== undefined) entry[k] = b[k]
      return { ok: true }
    },
  },
  {
    m: 'DELETE', re: /^\/api\/knowledge$/, h: (c) => {
      const scope = c.query.get('scope'), id = c.query.get('id')
      state.knowledge = state.knowledge.filter((x) => !(x.scope === scope && x.id === id))
      return { ok: true }
    },
  },
  {
    m: 'POST', re: /^\/api\/knowledge\/batch-delete$/, h: (c) => {
      const b = c.body || {}
      const ids = new Set(b.ids || [])
      const before = state.knowledge.length
      state.knowledge = state.knowledge.filter((x) => !(x.scope === b.scope && ids.has(x.id)))
      const deleted = before - state.knowledge.length
      addOpLog('knowledge', 'knowledge_delete', `面板批量删除知识库文档 ${b.scope}/${deleted} 篇`)
      return { ok: true, deleted }
    },
  },

  // 扩展文件读取（放最后，避免吞掉上面的 config 路由）
  {
    m: 'GET', re: /^\/api\/files\/(mcp|prompt|hooks|commands)$/, h: (c) => ({ content: state.files[c.params[0]] ?? '' }),
  },

  // 插件市场
  { m: 'GET', re: /^\/api\/marketplace\/info$/, h: marketInfo },
  { m: 'GET', re: /^\/api\/marketplace\/plugins$/, h: marketPluginsList },
  {
    m: 'GET', re: /^\/api\/marketplace\/plugins\/([^/]+)$/, h: (c) => import(`./seed/marketplace_detail_${decodeURIComponent(c.params[0])}.json`).then((m) => {
      const d = rebase(m.default)
      const v = state.installed[c.params[0]]
      d.installed = !!v
      d.installed_version = v || ''
      d.installed_commit = v ? 'e3a1c9f' : ''
      return d
    }).catch(() => ({ status: 404, body: { error: '插件不存在' } })),
  },
  { m: 'GET', re: /^\/api\/marketplace\/status$/, h: marketStatus },
  {
    m: 'POST', re: /^\/api\/marketplace\/(install|uninstall|batch|rollback)$/, h: (c) => {
      const action = c.params[0]
      if (state.marketJob) return { status: 409, body: { error: '已有任务正在进行中，请稍候' } }
      const b = c.body || {}
      if (action === 'install') state.marketJob = { action, plugin_id: b.id, install: [b.id], uninstall: [], start: Date.now() }
      else if (action === 'uninstall') state.marketJob = { action, plugin_id: b.id, install: [], uninstall: [b.id], start: Date.now() }
      else if (action === 'batch') state.marketJob = { action, plugin_id: (b.install && b.install[0]) || (b.uninstall && b.uninstall[0]) || '', install: b.install || [], uninstall: b.uninstall || [], start: Date.now() }
      else return { ok: true } // rollback：演示环境直接成功
      return { ok: true }
    },
  },
  {
    m: 'POST', re: /^\/api\/marketplace\/oauth\/start$/, h: () => ({ user_code: 'ABCD-1234', verification_uri: 'https://github.com/login/device', expires_in: 899, interval: 5 }),
  },
  { m: 'GET', re: /^\/api\/marketplace\/oauth\/status$/, h: () => ({ active: false, status: 'pending', user: '', error: '' }) },
  { m: 'POST', re: /^\/api\/marketplace\/oauth\/cancel$/, h: () => ({ ok: true }) },

  // 自动更新
  {
    m: 'GET', re: /^\/api\/update\/info$/, h: () => {
      const info = rebase(seedUpdateInfo)
      if (state.updated) {
        info.currentCommit = info.remoteCommit
        info.updateAvailable = false
      }
      return info
    },
  },
  {
    m: 'POST', re: /^\/api\/update\/start$/, h: () => {
      if (state.updateJob) return { status: 409, body: { error: '已有更新任务正在进行中' } }
      state.updateJob = { start: Date.now() }
      addOpLog('update', 'update_start', '面板发起自动更新')
      return { ok: true }
    },
  },
  {
    m: 'GET', re: /^\/api\/update\/status$/, h: () => {
      const job = state.updateJob
      if (!job) return { running: false, restarting: false, phase: '', logs: [], error: '', errKind: '' }
      const t = (Date.now() - job.start) / 1000
      // 与 Update.vue 的 phases 对齐：env → fetch → deps → web → build → swap → restart
      const steps = [
        [0, 'env', '检查构建环境…', 'git 2.54.0 / go1.27.1 / node v24.16.0 / npm 11.13.0'],
        [1.5, 'fetch', '拉取远端代码…', 'git fetch origin main → b7d4f21'],
        [3.5, 'deps', 'go mod download …', '依赖已是最优'],
        [5.5, 'web', '构建管理面板前端…', 'npm ci && npm run build → dist 19 个资源'],
        [9.5, 'build', '编译 AniaBot…', 'go build -ldflags "-s -w" → build/AniaBot'],
        [13.5, 'swap', '替换二进制并准备重启…', '旧二进制已备份为 AniaBot.bak'],
        [15.5, 'restart', '重启 Bot…', '新版本 b7d4f21 已就绪'],
      ]
      const logs = steps.filter(([at]) => t >= at).flatMap(([, , ...ls]) => ls)
      const passed = steps.filter(([at]) => t >= at).length
      // done 阶段保持约 14s，确保前端 1.5s 轮询一定能观察到 running→done 的转换
      if (t >= 32) {
        state.updateJob = null
        return { running: false, restarting: false, phase: '', logs: [], error: '', errKind: '' }
      }
      if (t >= 18) {
        state.updated = true
        savePersisted()
        return { running: false, restarting: false, phase: 'done', logs: [...logs, '更新完成'], error: '', errKind: '' }
      }
      const phase = passed >= 7 ? 'restart' : steps[passed][1]
      return { running: true, restarting: t >= 15.5, phase, logs, error: '', errKind: '' }
    },
  },

  // 试聊室（面板内对话测试）
  {
    m: 'GET', re: /^\/api\/chatconsole\/targets$/, h: () => ({
      items: [
        { kind: 'test', name: '通用试聊' },
        ...buildContacts('groups').map((g) => ({ kind: 'group', id: 'qq:' + g.group_id, name: g.group_name, platform: 'qq' })),
        ...buildContacts('friends').map((f) => ({ kind: 'friend', id: 'qq:' + f.user_id, name: f.remark || f.nickname, platform: 'qq' })),
      ],
    }),
  },
  {
    m: 'GET', re: /^\/api\/chatconsole\/sessions$/, h: () => ({
      items: [...chatConsole.sessions]
        .sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at))
        .map(chatConsoleSessionPublic),
    }),
  },
  {
    m: 'POST', re: /^\/api\/chatconsole\/sessions$/, h: (c) => {
      const b = c.body || {}
      if (!['test', 'group', 'friend'].includes(b.target_kind)) return { status: 400, body: { error: 'target_kind 仅支持 test / group / friend' } }
      if (b.target_kind !== 'test' && !b.target_id) return { status: 400, body: { error: '绑定群聊/私聊时必须提供 target_id' } }
      const id = 'demo-' + hexId().slice(0, 6)
      const title = (b.title || '').trim() || b.target_name || (b.target_kind === 'test' ? '通用试聊' : b.target_kind === 'group' ? '群聊试聊' : '私聊试聊')
      const s = {
        id, title,
        target_kind: b.target_kind,
        target_id: b.target_kind === 'test' ? '' : (b.target_id || ''),
        target_name: b.target_kind === 'test' ? '通用试聊' : (b.target_name || ''),
        created_at: toLocalIso(new Date()), updated_at: toLocalIso(new Date()),
      }
      chatConsole.sessions.unshift(s)
      chatConsole.messages[id] = []
      addOpLog('system', 'chat_console_create', `面板新建试聊会话 ${id}（${s.target_kind} ${s.target_id}）`)
      return chatConsoleSessionPublic(s)
    },
  },
  {
    m: 'DELETE', re: /^\/api\/chatconsole\/sessions\/([^/]+)$/, h: (c) => {
      const id = decodeURIComponent(c.params[0])
      chatConsoleStop(id)
      chatConsole.sessions = chatConsole.sessions.filter((s) => s.id !== id)
      delete chatConsole.messages[id]
      addOpLog('system', 'chat_console_delete', `面板删除试聊会话 ${id}`)
      return { ok: true }
    },
  },
  {
    m: 'POST', re: /^\/api\/chatconsole\/sessions\/([^/]+)\/clear$/, h: (c) => {
      const id = decodeURIComponent(c.params[0])
      chatConsoleStop(id)
      chatConsole.messages[id] = []
      addOpLog('system', 'chat_console_clear', `面板清空试聊会话 ${id}`)
      return { ok: true }
    },
  },
  {
    m: 'GET', re: /^\/api\/chatconsole\/sessions\/([^/]+)\/messages$/, h: (c) => {
      const id = decodeURIComponent(c.params[0])
      const after = parseInt(c.query.get('after') || '0', 10) || 0
      const msgs = chatConsole.messages[id] || []
      // 与真实后端一致：返回 seq > after 的消息，并总是附带最后一条（刷新流式文本）
      const items = msgs.filter((m) => m.seq > after)
      if (msgs.length && msgs[msgs.length - 1].seq <= after) items.push(msgs[msgs.length - 1])
      return { items, busy: msgs.some((m) => m.status === 'running') }
    },
  },
  {
    m: 'POST', re: /^\/api\/chatconsole\/sessions\/([^/]+)\/send$/, h: (c) => {
      const id = decodeURIComponent(c.params[0])
      const text = ((c.body && c.body.text) || '').trim()
      if (!text) return { status: 400, body: { error: '消息不能为空' } }
      const s = chatConsole.sessions.find((x) => x.id === id)
      if (!s) return { status: 404, body: { error: '试聊会话不存在: ' + id } }
      const msgs = chatConsole.messages[id] || (chatConsole.messages[id] = [])
      if (msgs.some((m) => m.status === 'running')) return { status: 409, body: { error: '上一条消息还在生成中，请稍候或先停止' } }
      const now = toLocalIso(new Date())
      const userSeq = chatConsoleNextSeq(id)
      msgs.push({ seq: userSeq, role: 'user', status: 'ok', text, time: now })
      const asstSeq = userSeq + 1
      msgs.push({ seq: asstSeq, role: 'assistant', status: 'running', text: '', time: now })
      s.updated_at = now
      const reply = `演示模式下的假回复：我收到了「${text.slice(0, 40)}」。\n\n在真实部署里，这里会走完整的对话管线（系统提示词、记忆、知识库、工具调用与上下文压缩），回复只回显在面板，不会发送到任何平台。\n\n- 试试点「停止」中断生成\n- 也可以绑定一个真实群聊，验证该群的提示词覆盖与记忆`
      scheduleChatConsoleReply(id, asstSeq, reply)
      return { ok: true }
    },
  },
  {
    m: 'POST', re: /^\/api\/chatconsole\/sessions\/([^/]+)\/stop$/, h: (c) => {
      chatConsoleStop(decodeURIComponent(c.params[0]))
      return { ok: true }
    },
  },

  // 上下文管理（按会话查看完整 AI 上下文，支持清空 / 删除 / 导出）
  { m: 'GET', re: /^\/api\/contexts$/, h: () => ({ items: state.contexts.map((x) => x.session) }) },
  {
    m: 'GET', re: /^\/api\/contexts\/detail$/, h: (c) => {
      const key = c.query.get('key') || ''
      const found = state.contexts.find((x) => x.session.key === key)
      if (!found) return { status: 404, body: { error: '会话不存在或已无上下文：' + key } }
      return found.detail
    },
  },
  {
    m: 'GET', re: /^\/api\/contexts\/export$/, h: (c) => {
      const raw = c.query.get('keys') || ''
      const keys = raw ? raw.split(',').filter(Boolean) : null
      const items = state.contexts.filter((x) => !keys || keys.includes(x.session.key)).map((x) => x.detail)
      const scope = keys ? `${keys.length} 个会话` : '全部会话'
      addOpLog('system', 'context_export', `面板导出上下文（${scope}，${items.length} 份）`)
      const stamp = new Date()
      const pad = (n) => String(n).padStart(2, '0')
      const name = `aniabot-contexts-${stamp.getFullYear()}${pad(stamp.getMonth() + 1)}${pad(stamp.getDate())}-${pad(stamp.getHours())}${pad(stamp.getMinutes())}${pad(stamp.getSeconds())}.json`
      return {
        status: 200,
        body: JSON.stringify({ exported_at: toLocalIso(stamp), total: items.length, items }, null, 2),
        headers: { 'Content-Disposition': `attachment; filename="${name}"` },
      }
    },
  },
  {
    m: 'POST', re: /^\/api\/contexts\/clear$/, h: (c) => {
      const b = c.body || {}
      if (!b.all && (!Array.isArray(b.keys) || b.keys.length === 0)) {
        return { status: 400, body: { error: '请指定要清空的会话（keys）或传 all=true' } }
      }
      const targets = b.all ? state.contexts.map((x) => x.session.key) : [...new Set(b.keys.filter(Boolean))]
      if (targets.length > 500) return { status: 400, body: { error: '单次最多处理 500 个会话' } }
      const failed = []
      let cleared = 0
      let terminated = 0
      for (const key of targets) {
        const found = state.contexts.find((x) => x.session.key === key)
        if (!found) {
          failed.push({ key, error: '会话不存在或已无上下文' })
          continue
        }
        if (found.session.busy && !b.terminate) {
          failed.push({ key, error: '会话正在执行请求，需确认终止后才能操作' })
          continue
        }
        if (found.session.busy) terminated++
        state.contexts = state.contexts.filter((x) => x.session.key !== key)
        cleared++
      }
      if (cleared > 0) {
        addOpLog('system', b.all ? 'context_clear_all' : 'context_clear', `面板清空会话上下文（${cleared} 个会话，终止 ${terminated} 个请求）`)
      }
      return { ok: failed.length === 0, cleared, terminated, failed }
    },
  },
  {
    m: 'DELETE', re: /^\/api\/contexts$/, h: (c) => {
      const key = c.query.get('key') || ''
      if (!key) return { status: 400, body: { error: '缺少 key 参数' } }
      const found = state.contexts.find((x) => x.session.key === key)
      if (!found) return { status: 404, body: { error: '会话不存在或已无上下文：' + key } }
      const terminate = ['1', 'true', 'yes'].includes((c.query.get('terminate') || '').toLowerCase())
      if (found.session.busy && !terminate) {
        return { status: 409, body: { error: '会话正在执行请求，需确认终止后才能操作' } }
      }
      state.contexts = state.contexts.filter((x) => x.session.key !== key)
      addOpLog('system', 'context_delete', `面板删除会话 ${key}`)
      return { ok: true, key, deleted: true, terminated: Boolean(found.session.busy && terminate) }
    },
  },

  // 扫码登录（真实抓取为无可用源，如实呈现）
  { m: 'GET', re: /^\/api\/qrlogin\/sources$/, h: () => seedQrSources },
  { m: 'POST', re: /^\/api\/qrlogin\/([^/]+)\/start$/, h: () => ({ status: 400, body: { error: '没有可用的扫码登录源' } }) },
  { m: 'GET', re: /^\/api\/qrlogin\/([^/]+)\/status$/, h: () => ({ state: 'idle', detail: '', qr_data_url: '' }) },
  { m: 'POST', re: /^\/api\/qrlogin\/([^/]+)\/verify$/, h: () => ({ ok: 'true' }) },
]

// 分发入口

export function route(method, url, init) {
  if (!url.startsWith('/api/')) return null
  const qAt = url.indexOf('?')
  const path = qAt === -1 ? url : url.slice(0, qAt)
  const query = new URLSearchParams(qAt === -1 ? '' : url.slice(qAt + 1))
  let body
  if (init && typeof init.body === 'string') {
    try { body = JSON.parse(init.body) } catch { body = undefined }
  }
  for (const r of routes) {
    if (r.m !== method) continue
    const m = r.re.exec(path)
    if (!m) continue
    const result = r.h({ params: m.slice(1), query, body, init })
    if (result && typeof result.then === 'function') return result.then(normalize)
    return normalize(result)
  }
  return { status: 404, body: { error: '演示环境未实现该接口' } }
}
function normalize(result) {
  if (result === undefined || result === null) return { status: 200, body: { ok: true } }
  // 仅当 status 是合法 HTTP 状态码时才视为响应描述符；业务载荷本身可能带 status 字段
  // （如 oauth/status 返回 { status: 'pending' }），不能一概透传为响应状态
  if (typeof result.status === 'number' && result.status >= 200 && result.status <= 599) return result
  return { status: 200, body: result }
}
