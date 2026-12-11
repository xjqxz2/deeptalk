/**
 * 对话 Store：会话列表、消息、模型选择与 SSE 流式生成。
 * 设计要点：
 * - 流式增量直接写入消息对象，Vue 的批处理天然合帧；不要每个 token 触发一次滚动计算；
 * - 客户端中断使用 AbortController，服务端会保留已输出内容并标记 stopped；
 * - 重新生成覆盖最后一条回答，不重复插入用户消息。
 */
import { computed, reactive, ref } from 'vue'
import { defineStore } from 'pinia'
import { ApiError, conversationGroup, signatureHeadersFor } from '@deeptalk/shared'
import type {
  A2UIMessage,
  Attachment,
  ChatMessage,
  Conversation,
  ModelInfo,
  SearchActivity,
  SearchSource,
  StreamMeta,
  StreamUsage,
} from '@deeptalk/shared'
import * as chatApi from '@/services/chat'
import { useUserStore } from './user'

/** 会话分组顺序。 */
const GROUP_ORDER = ['今天', '7 天内', '30 天内', '更早'] as const

/** 文档扩展名：这些交给服务端抽正文。 */
/**
 * 允许作为「文档」上传的扩展名。
 *
 * 必须与后端 internal/attachment 的分类保持一致：
 * 后端认不出来的类型会被当成未知文件，前端在这里拦掉可以少一次无用上传。
 * Office 只收 OOXML（docx/xlsx/pptx）；老式二进制 doc/xls/ppt 后端读不了正文，
 * 前端会用 LEGACY_OFFICE_EXTENSIONS 给出「请另存为 xxx」的提示。
 */
const DOC_EXTENSIONS = [
  '.md', '.markdown', '.txt', '.log', '.csv', '.tsv', '.json', '.yaml', '.yml',
  '.toml', '.ini', '.conf', '.xml', '.html', '.htm', '.css', '.js', '.ts',
  '.vue', '.py', '.go', '.rs', '.java', '.kt', '.c', '.h', '.cpp', '.sh',
  '.sql', '.svg', '.pdf',
  '.docx', '.xlsx', '.pptx',
]

/** 老式 Office 扩展名 → 建议另存为的新格式。后端不支持解析，提前说清楚，别让用户白等。 */
const LEGACY_OFFICE_HINT: Record<string, string> = {
  '.doc': '.docx',
  '.xls': '.xlsx',
  '.ppt': '.pptx',
}

/** 是不是图片。 */
function isImageFile(file: File): boolean {
  return file.type.startsWith('image/') && file.type !== 'image/svg+xml'
}

/**
 * 判断一个文件能不能拖进来。
 * 不能只看 MIME：拖 .md 时浏览器给的 type 常是空串或 application/octet-stream。
 */
function isSupportedFile(file: File): boolean {
  if (isImageFile(file)) return true
  const name = file.name.toLowerCase()
  if (DOC_EXTENSIONS.some((ext) => name.endsWith(ext))) return true
  return file.type.startsWith('text/') || file.type === 'application/pdf'
}

/** SSE 事件块。 */
interface SSEBlock {
  event: string
  data: string
  /** 服务端事件序号，用于断线续传 */
  id?: number
}

/** 单个会话的运行态；流式生成可以同时在多个会话中进行。 */
interface ConversationRun {
  conversation: Conversation
  messages: ChatMessage[]
  generating: boolean
  loaded: boolean
  abortController: AbortController | null
}

/** 解析一个 SSE 事件块，忽略注释行与空块。 */
function parseSSEBlock(block: string): SSEBlock | null {
  let event = 'message'
  let id = 0
  const dataLines: string[] = []
  for (const rawLine of block.split('\n')) {
    const line = rawLine.replace(/\r$/, '')
    if (line.startsWith('event:')) {
      event = line.slice(6).trim()
    } else if (line.startsWith('id:')) {
      id = Number.parseInt(line.slice(3).trim(), 10) || 0
    } else if (line.startsWith('data:')) {
      dataLines.push(line.slice(5).replace(/^ /, ''))
    }
  }
  if (dataLines.length === 0) return null
  return {
    event, data: dataLines.join('\n'), id }
}

export const useChatStore = defineStore('chat', () => {
  const userStore = useUserStore()

  /** 会话列表。 */
  const conversations = ref<Conversation[]>([])
  /** 可用模型。 */
  const models = ref<ModelInfo[]>([])
  /**
   * 管理员为该用户指定的模型 ID；0 表示没指定。
   * 指定后模型选择器会锁住——服务端本来就会忽略用户的选择，
   * 界面上还让点就是「选了没反应」。
   */
  const pinnedModelId = ref(0)
  /** 当前会话。 */
  const current = ref<Conversation | null>(null)
  /** 当前会话消息；切换会话时指向对应 ConversationRun.messages。 */
  const messages = ref<ChatMessage[]>([])
  /** 每个会话独立的运行态，支持后台并行生成。 */
  const runs = reactive(new Map<number, ConversationRun>())
  /** 侧栏搜索关键词。 */
  const searchKeyword = ref('')
  /** 当前选中的模型主键。 */
  const selectedModelId = ref(0)
  /** 待发送的图片附件。 */
  const attachments = ref<Attachment[]>([])
  /** 图片上传中。 */
  const uploading = ref(false)
  /** 列表加载中。 */
  const loadingConversations = ref(false)
  /** 消息加载中。 */
  const loadingMessages = ref(false)
  /** 列表级错误。 */
  const listError = ref('')
  /** 新建会话后待发送的首条消息。 */
  const pendingPrompt = ref<string | null>(null)
  /** 当前会话对应的运行态。 */
  const currentRun = computed(() => (current.value ? runs.get(current.value.id) ?? null : null))
  /** 当前会话是否正在生成；其他会话的生成不会锁住当前输入框。 */
  const generating = computed(() => currentRun.value?.generating ?? false)
  /** 会话加载序号，用于丢弃切换页面后返回的旧请求。 */
  let loadSeq = 0

  /** 当前选中的模型对象。 */
  const selectedModel = computed(() => models.value.find((item) => item.id === selectedModelId.value) ?? null)

  /** 确保会话有一个运行态，并更新其中的会话对象。 */
  function ensureRun(conversation: Conversation): ConversationRun {
    let run = runs.get(conversation.id)
    if (!run) {
      run = reactive<ConversationRun>({
        conversation,
        messages: [],
        generating: false,
        loaded: false,
        abortController: null,
      })
      runs.set(conversation.id, run)
    } else {
      run.conversation = conversation
    }
    return run
  }

  /** 按数字 ID 或 public_id 查找运行态。 */
  function findRun(id: number | string): ConversationRun | null {
    const text = String(id)
    for (const run of runs.values()) {
      if (String(run.conversation.id) === text || run.conversation.public_id === text) return run
    }
    return null
  }

  /** 切换当前会话到指定运行态，并同步模型选择。 */
  function activateRun(run: ConversationRun): void {
    current.value = run.conversation
    messages.value = run.messages
    if (
      run.conversation.model_id &&
      models.value.some((item) => item.id === run.conversation.model_id)
    ) {
      selectedModelId.value = run.conversation.model_id
    }
  }

  /** 侧栏用：仍有后台生成的会话 ID。 */
  const generatingIds = computed(() => {
    const ids: number[] = []
    for (const run of runs.values()) {
      if (run.generating) ids.push(run.conversation.id)
    }
    return ids
  })

  /** 同步会话标题到运行态、当前会话和侧栏。 */
  function updateTitle(id: number, title: string): void {
    const run = runs.get(id)
    if (run) run.conversation.title = title
    if (current.value?.id === id) current.value.title = title
    const hit = conversations.value.find((item) => item.id === id)
    if (hit) hit.title = title
  }

  /** 按设计稿分组后的会话列表。 */
  const groupedConversations = computed(() => {
    const buckets = new Map<string, Conversation[]>()
    for (const item of conversations.value) {
      const group = conversationGroup(item.updated_at)
      const list = buckets.get(group) ?? []
      list.push(item)
      buckets.set(group, list)
    }
    return GROUP_ORDER.filter((group) => buckets.has(group)).map((group) => ({
      label: group,
      items: buckets.get(group) ?? [],
    }))
  })

  /** 加载模型列表，并恢复用户上次选择的模型。 */
  async function loadModels(): Promise<void> {
    const data = await chatApi.listModels()
    models.value = data.items
    pinnedModelId.value = data.pinned_model_id ?? 0
    if (pinnedModelId.value > 0) {
      // 指定了就直接用它，并且不写 localStorage：这是管理员的设定，不是用户偏好
      selectedModelId.value = pinnedModelId.value
      return
    }
    const stored = Number(localStorage.getItem('deeptalk.model'))
    const valid = data.items.some((item) => item.id === selectedModelId.value)
    if (!valid && stored && data.items.some((item) => item.id === stored)) {
      selectedModelId.value = stored
    }
    if (!data.items.some((item) => item.id === selectedModelId.value)) {
      selectedModelId.value = data.items.find((item) => item.is_default)?.id ?? data.items[0]?.id ?? 0
      try {
        localStorage.setItem('deeptalk.model', String(selectedModelId.value))
      } catch {
        // 忽略存储失败
      }
    }
  }

  /** 切换模型；只影响下一条消息，不追溯历史。 */
  function setModel(id: number): void {
    selectedModelId.value = id
    localStorage.setItem('deeptalk.model', String(id))
  }

  /** 加载会话列表；搜索关键字由侧栏防抖后传入。 */
  async function loadConversations(keyword = searchKeyword.value): Promise<void> {
    loadingConversations.value = true
    listError.value = ''
    try {
      const data = await chatApi.listConversations(keyword)
      conversations.value = data.items
      // 后台流结束也会刷新标题；同步所有运行态，而不只是当前会话
      for (const item of data.items) {
        const run = runs.get(item.id)
        if (run) run.conversation.title = item.title
      }
      if (current.value) {
        const hit = data.items.find((item) => item.id === current.value?.id)
        if (hit) current.value.title = hit.title
      }
    } catch (error) {
      listError.value = error instanceof ApiError ? error.message : '会话列表加载失败'
    } finally {
      loadingConversations.value = false
    }
  }

  /** 搜索会话。 */
  async function search(keyword: string): Promise<void> {
    searchKeyword.value = keyword
    await loadConversations(keyword)
  }

  /** 新建空会话，不改变当前消息（由页面决定是否跳转）。 */
  async function createConversation(): Promise<Conversation> {
    const data = await chatApi.createConversation()
    conversations.value = [data.conversation, ...conversations.value]
    loadSeq += 1
    loadingMessages.value = false
    const run = ensureRun(data.conversation)
    run.messages = []
    run.loaded = true
    activateRun(run)
    return data.conversation
  }

  /**
   * 打开会话。若该会话仍在后台生成，直接切回活动消息数组，不打断流；
   * 其他会话的生成也不受影响。
   */
  /**
   * 后台生成跟进：生成与连接解耦后，用户可能在没有连接时让它继续跑。
   * 这里定期同步进度，跑完拉一次最终内容，用户不用手动刷新。
   */
  const backgroundWatch = new Set<number>()

  async function watchBackgroundRun(id: number): Promise<void> {
    if (backgroundWatch.has(id)) return
    const initial = await chatApi.streamState(id).catch(() => null)
    if (!initial?.running) return
    backgroundWatch.add(id)
    try {
      for (let tick = 0; tick < 240; tick += 1) {
        await new Promise((resolve) => setTimeout(resolve, 2500))
        const run = findRun(id)
        if (!run || run.generating) return
        const latest = await chatApi.streamState(id).catch(() => null)
        if (current.value?.id === id) {
          const data = await chatApi.getConversation(id).catch(() => null)
          const target = findRun(id)
          // 就地替换：messages.value 持有的是同一个数组引用，
          // 直接赋值新数组会让界面继续渲染旧数组（看不到后台生成的进度）。
          if (data && target && !target.generating) {
            target.messages.splice(0, target.messages.length, ...data.messages)
          }
        }
        if (!latest?.running) {
          void userStore.refreshUsage().catch(() => undefined)
          return
        }
      }
    } finally {
      backgroundWatch.delete(id)
    }
  }

  async function loadConversation(id: number | string): Promise<void> {
    const existing = findRun(id)
    if (existing?.generating) {
      loadSeq += 1
      loadingMessages.value = false
      activateRun(existing)
      return
    }
    const token = ++loadSeq
    loadingMessages.value = true
    try {
      const data = await chatApi.getConversation(id)
      if (token !== loadSeq) return
      const run = ensureRun(data.conversation)
      if (!run.generating) {
        run.messages = data.messages
        run.loaded = true
      }
      activateRun(run)
      // 服务端可能还在后台生成这一轮：跟进进度，完成后再刷新
      if (!run.generating) void watchBackgroundRun(data.conversation.id)
      // 空会话保留用户在空态选择的模型；已有消息的会话恢复其最近模型
      if (!run.generating && data.messages.length > 0) {
        const modelID = data.conversation.model_id
        if (modelID && models.value.some((item) => item.id === modelID)) {
          selectedModelId.value = modelID
        }
      }
    } finally {
      if (token === loadSeq) loadingMessages.value = false
    }
  }

  /**
   * 拉取当前会话在 afterId 之后的新消息并追加。
   * 定时任务执行完会把结果写回原会话，这里靠轮询把它取回来，
   * 用户停留在对话页时就能直接看到，不用手动刷新。
   */
  async function pollNewMessages(conversationId: number): Promise<number> {
    const run = runs.get(conversationId)
    // 正在流式生成时不要并行拉取，SSE 会自己带来增量
    if (!run || run.generating) return 0
    const lastId = run.messages.length ? run.messages[run.messages.length - 1].id : 0
    if (!lastId) return 0
    const data = await chatApi.getMessagesAfter(conversationId, lastId).catch(() => null)
    if (!data || data.messages.length === 0) return 0
    const known = new Set(run.messages.map((item) => item.id))
    const fresh = data.messages.filter((item) => !known.has(item.id))
    if (fresh.length === 0) return 0
    // 用 splice 就地追加，保持 messages 的数组引用不变
    run.messages.splice(run.messages.length, 0, ...fresh)
    return fresh.length
  }

  /** 重命名当前或指定会话。 */
  async function renameConversation(id: number, title: string): Promise<void> {
    const data = await chatApi.renameConversation(id, title)
    updateTitle(id, data.conversation.title)
  }

  /** 删除会话并从列表移除。 */
  async function deleteConversation(id: number): Promise<void> {
    const run = runs.get(id)
    run?.abortController?.abort()
    await chatApi.deleteConversation(id)
    runs.delete(id)
    conversations.value = conversations.value.filter((item) => item.id !== id)
    if (current.value?.id === id) {
      loadSeq += 1
      loadingMessages.value = false
      current.value = null
      messages.value = []
    }
  }

  /** 批量删除会话：逐个中止正在生成的流，再一次性删库。 */
  async function deleteConversations(ids: number[]): Promise<number> {
    if (!ids.length) return 0
    const unique = Array.from(new Set(ids))
    for (const id of unique) {
      runs.get(id)?.abortController?.abort()
    }
    const result = await chatApi.batchDeleteConversations(unique)
    const removed = new Set(result.ids ?? unique)
    for (const id of removed) {
      runs.delete(id)
    }
    conversations.value = conversations.value.filter((item) => !removed.has(item.id))
    // 当前会话被删掉时清空右侧，避免停留在已删除的对话上
    if (current.value && removed.has(current.value.id)) {
      loadSeq += 1
      loadingMessages.value = false
      current.value = null
      messages.value = []
    }
    return removed.size
  }

  /** 记录待发送的新会话首条消息。 */
  function queuePrompt(text: string): void {
    pendingPrompt.value = text
  }

  /** 取出并清空待发送消息。 */
  function consumePendingPrompt(): string | null {
    const text = pendingPrompt.value
    pendingPrompt.value = null
    return text
  }

  /** 回到空态草稿：清空当前会话但保留历史列表。 */
  /** 上传图片；只保留最近 4 张，单张上限与后端保持一致（8MB）。 */
  /**
   * 上传待发送附件：图片走视觉，文档（MD / 文本 / PDF）由服务端抽正文。
   * 判断类型以扩展名兜底：很多浏览器给 .md 的 type 是空串。
   */
  async function uploadFiles(files: File[]): Promise<void> {
    const accepted = files.filter((file) => isSupportedFile(file))
    if (!accepted.length) {
      // 老式 Office（.doc/.xls/.ppt）单独提示：后端抽不出正文，
      // 笼统说「不支持」用户不知道该换什么格式。
      const legacy = files.find((file) => {
        const name = file.name.toLowerCase()
        return Object.keys(LEGACY_OFFICE_HINT).some((ext) => name.endsWith(ext))
      })
      if (legacy) {
        const lower = legacy.name.toLowerCase()
        const ext = Object.keys(LEGACY_OFFICE_HINT).find((item) => lower.endsWith(item)) ?? ''
        throw new Error(`暂不支持 ${ext} 格式，请另存为 ${LEGACY_OFFICE_HINT[ext]} 再上传`)
      }
      throw new Error('不支持这种文件，可以拖图片、Markdown、文本、PDF 或 Word/Excel/PPT 文档')
    }
    const remaining = 4 - attachments.value.length
    if (remaining <= 0) {
      throw new Error('单条消息最多 4 个附件')
    }
    uploading.value = true
    try {
      for (const file of accepted.slice(0, remaining)) {
        // 图片 8MB、文档 20MB：文档要抽正文，放宽一些
        const limit = isImageFile(file) ? 8 * 1024 * 1024 : 20 * 1024 * 1024
        if (file.size > limit) {
          throw new Error(`${file.name} 超过 ${Math.round(limit / 1024 / 1024)}MB`)
        }
        const data = await chatApi.uploadAttachment(file)
        attachments.value.push(data.attachment)
      }
    } finally {
      uploading.value = false
    }
  }

  /** 移除一张待发送图片。 */
  function removeAttachment(id: number): void {
    attachments.value = attachments.value.filter((item) => item.id !== id)
  }

  /** 清空待发送图片。 */
  function clearAttachments(): void {
    attachments.value = []
  }

  function startNewDraft(): void {
    // 只重置当前草稿，不打断其他会话的后台生成
    loadSeq += 1
    loadingMessages.value = false
    current.value = null
    messages.value = []
    pendingPrompt.value = null
    searchKeyword.value = ''
    attachments.value = []
  }

  /** 停止生成：只中断当前会话，其他会话继续。 */
  function stop(): void {
    const conversationID = current.value?.id
    currentRun.value?.abortController?.abort()
    // 服务端生成与连接解耦，必须显式通知它停止，否则会继续消耗 token
    if (conversationID) void chatApi.stopGeneration(conversationID).catch(() => undefined)
  }

  /** 更新本地消息的反馈状态。 */
  async function feedback(message: ChatMessage, rating: 'up' | 'down'): Promise<void> {
    const next = message.feedback === rating ? '' : rating
    const previous = message.feedback
    message.feedback = next
    if (message.id <= 0) return
    try {
      await chatApi.sendFeedback(message.id, next)
    } catch {
      message.feedback = previous
      throw new Error('反馈失败，请稍后重试')
    }
  }

  /**
   * 发送消息或重新生成。
   * 调用前必须已有 current 会话；同一会话生成中禁止重复提交。
   */
  /**
   * 插话：生成过程中补一句话。
   * 本地先挂一条"排队中"的消息，服务端在当前轮结束后把它并入对话并继续生成。
   */
  async function interject(conversationID: number, content: string): Promise<void> {
    const run = currentRun.value
    if (!run) return
    const optimistic: ChatMessage = reactive({
      id: -Date.now(),
      role: 'user',
      content,
      reasoning: '',
      status: 'queued',
      model_name: '',
      input_tokens: 0,
      output_tokens: 0,
      duration_ms: 0,
      feedback: '',
      interjection: true,
      created_at: new Date().toISOString(),
    })
    run.messages.push(optimistic)
    try {
      await chatApi.interject(conversationID, content)
      // 排队超时兜底：60 秒还没被处理就提示，避免永久「排队中」
      window.setTimeout(() => {
        if (optimistic.status === 'queued') {
          optimistic.status = 'error'
          optimistic.error = '插话未被处理，请重新发送'
        }
      }, 60_000)
    } catch (error) {
      // 当前没有正在生成的回答：撤掉排队消息，改为普通发送
      run.messages = run.messages.filter((item) => item !== optimistic)
      throw error
    }
  }

  async function send(
    content: string,
    options: { regenerate?: boolean; uiAction?: { name: string; context: Record<string, unknown> } } = {},
  ): Promise<void> {
    const conversation = current.value
    const run = currentRun.value
    if (!conversation || !run) return
    const regenerate = options.regenerate === true
    const uiAction = options.uiAction
    const text = content.trim()
    // 生成中不再拒绝输入：改为插话，服务端在当前轮结束后接着处理
    if (run.generating && !regenerate && text) {
      await interject(conversation.id, text)
      return
    }
    if (run.generating) return
    const pendingAttachments = regenerate ? [] : [...attachments.value]
    if (!regenerate && !text && pendingAttachments.length === 0) return
    if (!selectedModelId.value) {
      throw new ApiError('当前没有可用模型，请联系管理员', 3001, 400)
    }
    const targetMessages = run.messages
    if (regenerate) {
      // 服务端会删除旧回答；前端先移除本地最后一条助手消息，保持界面不重复
      while (targetMessages.length > 0 && targetMessages[targetMessages.length - 1].role === 'assistant') {
        targetMessages.pop()
      }
    } else {
      targetMessages.push({
        id: -Date.now(),
        role: 'user',
        content: text,
        reasoning: '',
        status: 'complete',
        model_name: '',
        input_tokens: 0,
        output_tokens: 0,
        duration_ms: 0,
        feedback: '',
        attachments: pendingAttachments,
        created_at: new Date().toISOString(),
      })
    }
    // 必须使用 reactive 包装后再 push，否则后续直接改原始对象不会触发视图更新
    const assistant = reactive<ChatMessage>({
      id: -(Date.now() + 1),
      role: 'assistant',
      content: '',
      reasoning: '',
      status: 'streaming',
      model_name: selectedModel.value?.display_name ?? '',
      input_tokens: 0,
      output_tokens: 0,
      duration_ms: 0,
      feedback: '',
      created_at: new Date().toISOString(),
    })
    targetMessages.push(assistant)
    // 插话轮会复用一个连接继续推流：meta 到达时把写入目标切到新的助手消息
    let activeAssistant = assistant
    run.generating = true
    const controller = new AbortController()
    run.abortController = controller
    const conversationID = conversation.id
    let finished = false

    // 图片随消息一起发出后立即从草稿移除，避免切到另一个会话时串图
    if (!regenerate && pendingAttachments.length > 0) {
      const sentIDs = new Set(pendingAttachments.map((item) => item.id))
      attachments.value = attachments.value.filter((item) => !sentIDs.has(item.id))
    }

    /** 处理单个 SSE 事件。 */
    const applyEvent = (block: SSEBlock): void => {
      let payload: unknown
      try {
        payload = JSON.parse(block.data)
      } catch {
        return
      }
      switch (block.event) {
        case 'meta': {
          const meta = payload as StreamMeta
          // 插话轮：把本地"排队中"的消息换成服务端落库后的真实消息
          if (meta.user_message?.interjection) {
            for (let index = targetMessages.length - 1; index >= 0; index -= 1) {
              const candidate = targetMessages[index]
              if (candidate.role === 'user' && candidate.status === 'queued') {
                candidate.id = meta.user_message.id
                candidate.created_at = meta.user_message.created_at
                candidate.input_tokens = meta.user_message.input_tokens
                candidate.status = 'complete'
                break
              }
            }
          }
          if (meta.user_message?.interjection) {
            const next = reactive<ChatMessage>({
              id: meta.assistant_message_id,
              role: 'assistant',
              content: '',
              reasoning: '',
              status: 'streaming',
              model_name: meta.model_name ?? '',
              input_tokens: 0,
              output_tokens: 0,
              duration_ms: 0,
              feedback: '',
              created_at: new Date().toISOString(),
            })
            targetMessages.push(next)
            activeAssistant = next
            return
          }
          assistant.id = meta.assistant_message_id
          assistant.model_name = meta.model_name
          assistant.created_at = meta.user_message?.created_at ?? assistant.created_at
          if (!regenerate) {
            // 用服务端返回的真实 ID 替换本地乐观消息
            for (let index = targetMessages.length - 2; index >= 0; index -= 1) {
              const candidate = targetMessages[index]
              if (candidate.role === 'user' && candidate.id < 0) {
                candidate.id = meta.user_message.id
                candidate.created_at = meta.user_message.created_at
                candidate.input_tokens = meta.user_message.input_tokens
                if (meta.user_message.attachments?.length) {
                  candidate.attachments = meta.user_message.attachments
                }
                break
              }
            }
          }
          if (meta.title) updateTitle(conversationID, meta.title)
          break
        }
        case 'reasoning':
          activeAssistant.reasoning += (payload as { delta: string }).delta ?? ''
          break
        case 'delta': {
          const delta = (payload as { delta: string }).delta ?? ''
          if (delta) activeAssistant.activity = undefined
          activeAssistant.content += delta
          break
        }
        case 'reasoning_reset':
          // 服务端重试前清空上一段思考，避免时间线里出现两段重复推理
          activeAssistant.reasoning = ''
          break
        case 'tool_call': {
          const call = payload as {
            id: string
            name: string
            kind?: string
            input?: { queries?: string[]; urls?: string[] } & Record<string, unknown>
          }
          activeAssistant.toolBlocks = [
            ...(activeAssistant.toolBlocks ?? []),
            {
              id: call.id,
              name: call.name,
              kind: call.kind ?? 'search',
              queries: call.input?.queries ?? [],
              urls: call.input?.urls ?? [],
              input: call.input as Record<string, unknown> | undefined,
              status: 'running',
            },
          ]
          break
        }
        case 'tool_result': {
          const result = payload as { id: string; ok?: boolean }
          const block = (activeAssistant.toolBlocks ?? []).find((item) => item.id === result.id)
          if (block) block.status = result.ok === false ? 'failed' : 'done'
          break
        }
        case 'search':
          activeAssistant.searching = true
          break
        case 'activity':
          activeAssistant.activity = payload as SearchActivity
          break
        case 'a2ui': {
          const messages = (payload as { messages?: A2UIMessage[] }).messages ?? []
          activeAssistant.a2ui = [...(activeAssistant.a2ui ?? []), ...messages]
          break
        }
        case 'sources':
          activeAssistant.sources = (payload as { items: SearchSource[] }).items ?? []
          activeAssistant.searching = false
          break
        case 'notice': {
          const notice = payload as { message: string; interjection?: string }
          if (notice.interjection) {
            const stuck = run.messages.find((item) => item.role === 'user' && item.status === 'queued')
            if (stuck) {
              stuck.status = 'error'
              stuck.error = notice.message || '插话未处理，请重新发送'
            }
          }
          activeAssistant.notice = notice.message
          activeAssistant.searching = false
          activeAssistant.activity = undefined
          break
        }
        case 'usage': {
          const usage = payload as StreamUsage
          activeAssistant.input_tokens = usage.input_tokens
          activeAssistant.output_tokens = usage.output_tokens
          activeAssistant.duration_ms = usage.duration_ms
          activeAssistant.tokens_per_sec = usage.tokens_per_sec
          activeAssistant.character_count = usage.character_count
          break
        }
        case 'error':
          activeAssistant.status = 'error'
          activeAssistant.searching = false
          activeAssistant.activity = undefined
          activeAssistant.error = (payload as { message: string }).message || '生成失败，请重试'
          break
        case 'done': {
          const done = payload as {
            status: ChatMessage['status']
            title?: string
            task_marker?: string
          }
          activeAssistant.status = done.status ?? 'complete'
          activeAssistant.searching = false
          activeAssistant.activity = undefined
          // 本轮创建了定时任务时，立即显示标识，不必等刷新
          if (done.task_marker) activeAssistant.task_marker = done.task_marker
          finished = true
          if (done.title) updateTitle(conversationID, done.title)
          break
        }
        default:
          // ping 等保活事件无需处理
          break
      }
    }

    try {
      const streamPath = `/api/v1/c/conversations/${conversationID}/stream`
      // 断线续传：记住最后收到的事件序号，网络恢复后从这里接着收
      let lastSeq = 0
      const maxAttempts = 4
      for (let attempt = 1; attempt <= maxAttempts; attempt += 1) {
        const payload =
          attempt === 1
            ? {
                content: text,
                // 模型可能刚被管理员删除；selectedModel 只会在当前列表中存在
                model_id: selectedModel.value?.id ?? 0,
                attachment_ids: pendingAttachments.map((item) => item.id),
                regenerate,
                // 卡片动作：服务端据此告诉模型「这是点击，不是打字」
                ...(uiAction ? { ui_action: uiAction } : {}),
              }
            : { resume: true, last_seq: lastSeq }
        const streamBody = JSON.stringify(payload)
        const signHeaders = await signatureHeadersFor('POST', streamPath, streamBody)
        const response = await fetch(streamPath, {
          method: 'POST',
          credentials: 'include',
          headers: { 'Content-Type': 'application/json', ...signHeaders },
          body: streamBody,
          signal: controller.signal,
        })
        if (!response.ok) {
          let message = '生成失败，请稍后重试'
          let code = 2001
          try {
            const envelope = (await response.json()) as { code: number; msg: string }
            message = envelope.msg || message
            code = envelope.code ?? code
          } catch {
            // 非 JSON 错误体时保留默认文案
          }
          // 续传时服务端已经结束本轮：说明回答已落库，直接重拉消息
          if (attempt > 1) {
            await loadConversation(conversationID)
            finished = true
            break
          }
          throw new ApiError(message, code, response.status)
        }
        if (!response.body) {
          throw new ApiError('浏览器不支持流式响应', 2001, 0)
        }
        const reader = response.body.getReader()
        const decoder = new TextDecoder()
        let buffer = ''
        try {
          for (;;) {
            const { done, value } = await reader.read()
            if (done) break
            buffer += decoder.decode(value, { stream: true })
            let separator = buffer.indexOf('\n\n')
            while (separator >= 0) {
              const block = buffer.slice(0, separator)
              buffer = buffer.slice(separator + 2)
              const parsed = parseSSEBlock(block)
              if (parsed) {
                if (parsed.id) lastSeq = parsed.id
                applyEvent(parsed)
              }
              separator = buffer.indexOf('\n\n')
            }
          }
          const tail = parseSSEBlock(buffer)
          if (tail) {
            if (tail.id) lastSeq = tail.id
            applyEvent(tail)
          }
        } catch (readError) {
          // 读取中途断网：走下面的重连逻辑
          if (readError instanceof DOMException && readError.name === 'AbortError') throw readError
        }
        if (finished || assistant.status !== 'streaming') break
        if (attempt === maxAttempts) break
        // 断线后稍等再续传，界面提示正在重连
        assistant.notice = `网络中断，正在重新连接（${attempt}/${maxAttempts - 1}）…`
        await new Promise((resolve) => setTimeout(resolve, 600 * attempt))
        assistant.notice = ''
      }
      if (!finished && assistant.status === 'streaming') {
        assistant.status = assistant.content || assistant.reasoning ? 'stopped' : 'error'
        if (assistant.status === 'stopped') assistant.notice = '连接已中断，已保留当前内容'
        else assistant.error = '未收到回答，请重试'
      }
    } catch (error) {
      if (error instanceof DOMException && error.name === 'AbortError') {
        assistant.status = 'stopped'
      } else {
        assistant.status = 'error'
        assistant.error = error instanceof ApiError ? error.message : '生成失败，请重试'
      }
    } finally {
      run.generating = false
      if (run.abortController === controller) run.abortController = null
      // 刷新侧栏标题与用量，失败不打断对话
      await Promise.all([loadConversations(), userStore.refreshUsage()])
    }
  }

  /** 重新生成最后一条回答。 */
  async function regenerate(): Promise<void> {
    await send('', { regenerate: true })
  }

  /** 退出登录时中止所有后台生成并清空对话状态。 */
  function reset(): void {
    for (const run of runs.values()) {
      run.abortController?.abort()
      run.generating = false
      run.abortController = null
    }
    runs.clear()
    loadSeq += 1
    loadingMessages.value = false
    conversations.value = []
    messages.value = []
    current.value = null
    searchKeyword.value = ''
    pendingPrompt.value = null
    attachments.value = []
  }

  return {
    pollNewMessages,
    conversations,
    groupedConversations,
    models,
    current,
    messages,
    searchKeyword,
    pinnedModelId,
    selectedModel,
    selectedModelId,
    generating,
    generatingIds,
    attachments,
    uploading,
    loadingConversations,
    loadingMessages,
    listError,
    loadModels,
    setModel,
    uploadFiles,
    removeAttachment,
    clearAttachments,
    loadConversations,
    search,
    createConversation,
    loadConversation,
    renameConversation,
    deleteConversation,
    deleteConversations,
    queuePrompt,
    consumePendingPrompt,
    startNewDraft,
    send,
    stop,
    regenerate,
    feedback,
    reset,
  }
})
