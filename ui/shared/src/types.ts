/**
 * 双端共享的接口类型。
 * 说明：字段与 SPEC v1.0.0 的响应结构一一对应；新增字段先改契约再改类型。
 */

/** 统一响应信封。 */
export interface Envelope<T> {
  code: number
  msg: string
  data: T
}

/** 角色与套餐。 */
export type UserRole = 'admin' | 'user'
export type UserPlan = 'free' | 'pro' | 'ultimate' | 'unlimited'

/** C / B 端共用的账号结构。 */
export interface User {
  id: number
  email: string
  nickname: string
  role: UserRole
  plan: UserPlan
  /** 管理员为该用户指定的模型 ID；0 表示跟随平台默认 */
  pinned_model_id?: number
  quota_tokens: number
  used_tokens: number
  used_percent: number
  disabled: boolean
  created_at: string
  last_login_at: string | null
  last_login_city: string
  last_login_ip: string
  avatar_text: string
  /** 头像地址（小程序上传后） */
  avatar_url?: string
  /** 展示名：昵称优先，否则邮箱 */
  display_name?: string
  /** 邮箱是系统占位，尚未由用户补全 */
  email_placeholder?: boolean
  conversation_count: number
  message_count: number
  quota_reset_days: number
}

/** 用量卡片数据。 */
export interface UsageInfo {
  used_tokens: number
  quota_tokens: number
  used_percent: number
  reset_days: number
  plan: UserPlan
  limits?: PlanLimits
}

/** 套餐限额快照：月消费 + 三个滚动窗口的请求次数。 */
export interface PlanLimits {
  plan: { code: string; name: string; description: string }
  spend_cents: number
  spend_limit_cents: number
  requests_short: number
  requests_week: number
  requests_month: number
  short_resets_at: string
  week_resets_at: string
  month_resets_at: string
}

/** C 端模型选择项。 */
export interface ModelInfo {
  id: number
  model_id: string
  display_name: string
  description: string
  provider_name: string
  context_window: number
  is_default: boolean
}

/** 会话列表项。 */
export interface Conversation {
  id: number
  public_id: string
  title: string
  model_id: number
  updated_at: string
  message_count: number
}

/** 图片附件。 */
export interface Attachment {
  id: number
  name: string
  mime: string
  size: number
  width: number
  height: number
  url: string
  /** 类别：image 走视觉，document 抽正文注入上下文 */
  kind?: 'image' | 'document'
  /** 文档抽到的正文字符数（图片为 0） */
  chars?: number
}

/** 消息状态。 */
export type MessageStatus = 'complete' | 'streaming' | 'stopped' | 'error' | 'queued'

/** 联网检索来源。 */
export interface SearchSource {
  title: string
  url: string
  snippet: string
  /** 模型是否真正打开过该网页正文 */
  viewed?: boolean
}

/** 会话分享。 */
export interface ShareInfo {
  token: string
  created_at: string
}

/** 公开分享页的只读数据。 */
export interface SharedConversation {
  title: string
  owner: string
  shared_at: string
  messages: ChatMessage[]
}

/** A2UI v0.9 envelope，前端交给官方 Lit Renderer 处理。 */
export type A2UIMessage = Record<string, unknown>

/** 思考/检索过程中的实时状态，仅当前流式消息使用。 */
/** 一次工具调用的时间线块：call 原子出现，result 回来后原地变 done。 */
export interface ToolBlock {
  id: string
  name: string
  kind: 'search' | 'read' | 'browser' | string
  queries: string[]
  urls: string[]
  /** 外部工具（SSH 等）的原始入参，用于在工具条上显示主机/命令 */
  input?: Record<string, unknown>
  status: 'running' | 'done' | 'failed'
}

export type SearchActivityStatus = 'thinking' | 'searching' | 'opening' | 'reading' | 'found'

export interface SearchActivity {
  status: SearchActivityStatus
  label: string
  detail?: string
  url?: string
}

/** 消息结构（后端返回的持久化字段）。 */
export interface ChatMessage {
  id: number
  role: 'user' | 'assistant'
  content: string
  reasoning: string
  status: MessageStatus
  model_name: string
  input_tokens: number
  output_tokens: number
  duration_ms: number
  feedback: '' | 'up' | 'down'
  sources?: SearchSource[]
  searching?: boolean
  activity?: SearchActivity
  a2ui?: A2UIMessage[]
  /** 边想边做：模型在本轮里发起的工具调用（思考 ↔ 检索交替出现） */
  toolBlocks?: ToolBlock[]
  attachments?: Attachment[]
  created_at: string
  created_at_label?: string
  error?: string
  notice?: string
  tokens_per_sec?: number
  character_count?: number
  /** 生成过程中插入的一句话：服务端在当前轮结束后再处理 */
  interjection?: boolean
  /**
   * 定时任务标识，如「定时任务:股价提醒 执行间隔:30 分钟」，多条用中文分号「；」分隔。
   * 只有在此轮里创建了定时任务的助手消息才有；空串表示没有，前端按此渲染小徽标。
   */
  task_marker?: string
}

/** 注册开关等公开配置。 */
export interface AuthConfig {
  allow_registration: boolean
  has_users: boolean
  site_name: string
  web_search_enabled: boolean
}

/** 后台厂商卡片。 */
export interface ProviderInfo {
  id: number
  name: string
  code: string
  kind: 'deepseek' | 'openai' | 'aliyun' | 'moonshot' | 'custom'
  /** 接入方式：chat=OpenAI Chat Completions，responses=OpenAI Responses，anthropic=Anthropic Messages */
  api_style: 'chat' | 'responses' | 'anthropic'
  base_url: string
  api_key_masked: string
  has_api_key: boolean
  timeout_sec: number
  max_concurrency: number
  enabled: boolean
  verified: boolean
  status: 'active' | 'pending' | 'failed' | 'disabled'
  is_builtin: boolean
  is_default: boolean
  model_count: number
  last_latency_ms: number
  last_error: string
  /** 自定义请求头（仅后台可见） */
  headers: Record<string, string>
  models: AdminModel[]
}

/** 后台模型行。 */
export interface AdminModel {
  id: number
  provider_id: number
  provider_name: string
  model_id: string
  display_name: string
  description: string
  context_window: number
  max_concurrency: number
  enabled: boolean
  is_default: boolean
  is_fallback: boolean
  /** 价格（元 / 百万 token），由我们自己的计费层使用 */
  price_input: number
  price_cached_input: number
  price_output: number
}

/** 默认 / 兜底路由。 */
export interface Routing {
  default_model_id: number
  fallback_model_id: number
}

/** 厂商筛选计数。 */
export interface ProviderCounts {
  all: number
  builtin: number
  custom: number
  enabled: number
}

/** 接入健康。 */
export interface HealthItem {
  provider_id: number
  name: string
  ok: boolean
  latency_ms: number
}

export interface HealthInfo {
  upstreams_total: number
  upstreams_available: number
  errors_1h: number
  first_byte_p95_ms: number
  updated_at: string
  items: HealthItem[]
}

/** 最近变更。 */
export interface AuditItem {
  id: number
  actor_name: string
  action: string
  detail: string
  created_at: string
}

/** 后台用户统计。 */
export interface UserStats {
  total: number
  new_this_month: number
  active_7d: number
  active_rate: number
  monthly_tokens: number
  restricted: number
  quota_alert: number
  monthly_growth: number
}

/** 后台用户列表响应。 */
export interface UserListData {
  items: User[]
  total: number
  page: number
  page_size: number
  stats: UserStats
}

/** 后台概览。 */
export interface OverviewData {
  total_users: number
  new_this_month: number
  active_7d: number
  active_rate: number
  monthly_tokens: number
  monthly_growth: number
  restricted: number
  quota_alert: number
  providers_enabled: number
  models_enabled: number
  conversation_count: number
  monthly_messages: number
  health: HealthInfo
  recent_audits: AuditItem[]
}

/** 系统设置。 */
export interface SettingsInfo {
  allow_registration: boolean
  default_model_id: number
  fallback_model_id: number
  max_output_tokens: number
  site_name: string
  generation_timeout_sec: number
  /** 联网检索来源：self=自建，deepseek=DeepSeek 官方 Search API */
  search_provider: 'self' | 'deepseek' | 'builtin'
  search_deepseek_masked: string
  has_search_key: boolean
  /** DeepSeek 语音输入（ASR）密钥的掩码；空串表示未配置 */
  speech_deepseek_masked: string
  has_speech_key: boolean
  version: string
  storage_used_bytes: number
  storage_total_bytes: number
}

/** 用量时间序列。 */
export interface DailyUsage {
  date: string
  tokens: number
  messages: number
}

export interface UsageTimeline {
  days: DailyUsage[]
  totals: { tokens: number; messages: number }
}

/** 语音用量统计粒度：每时 / 每天 / 每月 / 每年。 */
export type SpeechStatsGranularity = 'hour' | 'day' | 'month' | 'year'

/** 语音用量统计里的一个时间桶。 */
export interface SpeechUsageBucket {
  /** 桶标识（完整时间）：小时 YYYY-MM-DD HH:00、天 YYYY-MM-DD、月 YYYY-MM、年 YYYY */
  key: string
  /** 图表横轴短标签：HH:00、MM-DD、YYYY-MM、YYYY */
  label: string
  /** 成功转写次数 */
  count: number
  /** 音频实际时长合计（毫秒） */
  duration_ms: number
  /** 计费秒数合计（逐条向上取整到秒后求和） */
  billable_seconds: number
}

/** 语音用量统计的窗口合计。 */
export interface SpeechUsageTotals {
  count: number
  duration_ms: number
  billable_seconds: number
}

/** 后台语音统计响应（GET /b/speech/stats）。 */
export interface SpeechStats {
  granularity: SpeechStatsGranularity
  /** 按时间升序、无数据的桶已补零 */
  buckets: SpeechUsageBucket[]
  totals: SpeechUsageTotals
}

/** 连接测试结果。 */
export interface TestResult {
  ok: boolean
  latency_ms: number
  models_found: number
  models: string[]
  message: string
}

/** 厂商保存请求。 */
export interface ProviderPayload {
  name: string
  kind: ProviderInfo['kind']
  api_style: ProviderInfo['api_style']
  base_url: string
  api_key?: string
  timeout_sec: number
  max_concurrency: number
  enabled: boolean
  is_default: boolean
  /** 自定义请求头；不传表示保持不变 */
  headers?: Record<string, string>
  models?: Array<{
    model_id: string
    display_name: string
    description: string
    context_window: number
    max_concurrency: number
    enabled: boolean
  }>
}

/** SSE 流式事件。 */
export interface StreamMeta {
  conversation_id: number
  assistant_message_id: number
  user_message_id: number
  user_message: {
    id: number
    role: 'user'
    content: string
    status: MessageStatus
    created_at: string
    input_tokens: number
    attachments?: Attachment[]
    /** 这条用户消息是否是生成过程中的插话 */
    interjection?: boolean
  }
  model_name: string
  model_id: number
  title: string
  deep_thinking: boolean
  web_search: boolean
}

export interface StreamUsage {
  input_tokens: number
  output_tokens: number
  total_tokens: number
  duration_ms: number
  tokens_per_sec: number
  character_count: number
}

/** 小橘记忆里的一条记录。 */
export interface MemoItem {
  id: number
  title: string
  content: string
  tags: string
  conversation_id: number
  created_at: string
  updated_at: string
  user_email?: string
}

/** 记忆的后台统计。 */
export interface MemoStats {
  total: number
  today: number
  last7: number
  users: number
  daily: Array<{ date: string; count: number }>
}

/* ---------- 个人 MCP 与 Skill（SPEC v1.1.0） ---------- */

/** MCP 传输方式：http = Streamable HTTP，sse = 旧版 SSE。 */
export type MCPTransport = 'http' | 'sse'

/**
 * 个人 MCP 与 Skill 的配额快照。
 * 说明：limit 为 -1 表示不限，页面需显示「不限」而不是数字。
 */
export interface PersonalQuota {
  /** 已用 MCP 服务器数 */
  mcp_used: number
  /** MCP 上限，-1 不限 */
  mcp_limit: number
  /** 已用 Skill 数 */
  skill_used: number
  /** Skill 上限，-1 不限 */
  skill_limit: number
  /** 当前套餐编码，如 free / pro */
  plan: string
}

/**
 * 个人 MCP 服务器。
 * 注意：服务端只回传 has_headers，不回传请求头具体值，避免令牌泄露；
 * 因此编辑时无法回填原有请求头，只能整体覆盖或清除。
 */
export interface PersonalMCPServer {
  id: number
  name: string
  url: string
  transport: MCPTransport
  enabled: boolean
  /** 最近一次探测到的工具数 */
  tool_count: number
  /** 最近一次连接错误，空串表示正常 */
  last_error: string
  /** 最近一次探测时间，从未探测为 null */
  last_checked_at: string | null
  /** 是否已配置自定义请求头（不含具体值） */
  has_headers: boolean
  created_at: string
}

/** 个人 Skill；列表接口不下发正文，只给摘要与长度。 */
export interface PersonalSkill {
  id: number
  name: string
  description: string
  /** zip 内文件数 */
  file_count: number
  /** 原始 zip 字节数 */
  size_bytes: number
  enabled: boolean
  created_at: string
}

/**
 * 新建 / 修改 MCP 服务器的请求体。
 * 修改（PATCH）时只传要改的字段：服务端把缺省字段当作「不修改」，
 * 但 headers 只要传了（哪怕是 {}）就会整体覆盖，所以不修改时不要带这个字段。
 */
export interface MCPServerPayload {
  name?: string
  url?: string
  transport?: MCPTransport
  headers?: Record<string, string>
  enabled?: boolean
}

/** 修改 Skill 的请求体：只改名称或开关。 */
export interface SkillPayload {
  name?: string
  enabled?: boolean
}

/* ---------- 定时任务 ---------- */

/** 任务状态：active = 运行中（到点触发），terminated = 已终止（不再触发）。 */
export type ScheduledTaskStatus = 'active' | 'terminated'

/**
 * 终止原因：
 * - condition_met：完成条件命中，自动终止
 * - max_runs：达到最大执行次数
 * - manual：用户手动停止
 * 运行中为空串。
 */
export type ScheduledTaskTerminatedReason = '' | 'condition_met' | 'max_runs' | 'manual'

/**
 * 定时任务：由小橘在对话里按用户要求创建，按固定间隔重复执行一段指令。
 * 字段与服务端 TaskResponse 一一对应，不要改名。
 */
export interface ScheduledTask {
  id: number
  name: string
  status: ScheduledTaskStatus
  /** 执行间隔（秒），服务端最小 300（5 分钟） */
  interval_seconds: number
  /** 完成条件（自然语言，每轮结束后由模型判定） */
  condition: string
  /** 每轮实际执行的指令 */
  prompt: string
  /** 最大执行次数，0 表示不限 */
  max_runs: number
  /** 已执行次数 */
  run_count: number
  /** 下次执行时间；已终止的任务该时间不再生效 */
  next_run_at: string
  /** 最近执行时间，从未执行为 null */
  last_run_at: string | null
  /** 最近一轮的结果摘要，可能较长 */
  last_result: string
  /** 终止原因，运行中为空串 */
  terminated_reason: ScheduledTaskTerminatedReason
  /** 创建任务所在的会话 */
  conversation_id: number
  created_at: string
}

/** 一条定时任务执行记录（详情接口最多返回最近 20 条）。 */
export interface ScheduledTaskRun {
  id: number
  /** 执行时间 */
  ran_at: string
  /** 本轮结果摘要 */
  result: string
  /** 本轮是否已满足完成条件 */
  condition_met: boolean
  /** 执行失败原因，空串表示正常 */
  error: string
}

/* ---------- 用户私有存储（user_store） ---------- */

/**
 * 一条私有存储记录（GET /c/store 的 items 元素）。
 * 字段与服务端 store.Info 一一对应，不要改名。
 * 注意：列表接口不返回明文值，要取值必须单独调 GET /c/store/:key。
 */
export interface StoreEntry {
  /** 键名，如 mcp.github.cookie / token.jira */
  key: string
  /** 值的明文字节数（库里存的是密文，这里按明文算配额） */
  size: number
  /** 备注，可能为空串 */
  note: string
  /** 更新时间（RFC3339） */
  updated_at: string
}

/**
 * 私有存储用量：已用字节数 / 总配额字节数（服务端每账号 1MB）。
 * 字段与服务端 store.Usage 一一对应。
 */
export interface StoreUsage {
  /** 已用字节 */
  used: number
  /** 总配额字节，服务端当前为 1MB（quota <= 0 表示未知，不画进度） */
  quota: number
}
