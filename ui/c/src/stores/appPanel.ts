/**
 * 右侧应用面板状态。
 *
 * 说明：应用本身跑在 deepapps 的容器里，由 nginx 在 `/apps/<app_id>/` 反代，
 * 这个 store 只负责「面板开没开、当前看哪个应用、宽度多少、最近用过哪些」，
 * 不做容器状态管理（那是 deepapps 的事）。
 */
import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { listApps, type AppSummary } from '@/services/apps'

/** 面板宽度在 localStorage 里的键名。 */
const WIDTH_KEY = 'dt-app-panel-width'
/** 最近打开的应用 ID 列表在 localStorage 里的键名。 */
const RECENT_KEY = 'dt-app-panel-recent'
/** 默认宽度（px）：刚好放得下一个常见的移动端布局预览。 */
const DEFAULT_WIDTH = 480
/** 最小宽度（px）：再窄 iframe 里的应用就没法用了。 */
const MIN_WIDTH = 320
/** 最大宽度（px）：留出空间给左侧对话，避免把正文挤没。 */
const MAX_WIDTH = 900
/** 最近应用列表最多保留几个，太多了切换条会换行。 */
const MAX_RECENT = 6
/** 应用 ID 的合法形态：字母数字下划线与短横线，2–64 位。 */
const APP_ID_PATTERN = /^[A-Za-z0-9_-]{2,64}$/

/**
 * 从一段文本里提取应用 ID。
 * 只认 `/apps/<id>` 这种路径，避免把普通链接误当成应用。
 */
function extractAppIDs(text: string): string[] {
  if (!text || !text.includes('/apps/')) return []
  // 每次都新建正则：带 g 的正则对象有 lastIndex 状态，复用会漏匹配
  const pattern = /\/apps\/([A-Za-z0-9_-]{2,64})/g
  const found: string[] = []
  let match = pattern.exec(text)
  while (match) {
    found.push(match[1])
    match = pattern.exec(text)
  }
  return found
}

/** 读取本地持久化的宽度，损坏或越界时回退默认值。 */
function readWidth(): number {
  try {
    const raw = Number(localStorage.getItem(WIDTH_KEY))
    if (Number.isFinite(raw) && raw >= MIN_WIDTH && raw <= MAX_WIDTH) return raw
  } catch {
    // 隐私模式下 localStorage 可能不可用，忽略即可
  }
  return DEFAULT_WIDTH
}

/** 读取最近打开的应用列表。 */
function readRecent(): string[] {
  try {
    const raw = localStorage.getItem(RECENT_KEY)
    if (!raw) return []
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed.filter((item): item is string => typeof item === 'string' && APP_ID_PATTERN.test(item)).slice(0, MAX_RECENT)
  } catch {
    return []
  }
}

/** 安全写 localStorage：失败只影响记住状态，不影响功能。 */
function persist(key: string, value: string): void {
  try {
    localStorage.setItem(key, value)
  } catch {
    // 忽略：隐私模式或配额满
  }
}

export const useAppPanelStore = defineStore('appPanel', () => {
  /** 面板是否展开。 */
  const open = ref(false)
  /** 当前在面板里打开的应用 ID；空串表示还没选。 */
  const appId = ref('')
  /** 面板宽度（px），桌面端可拖拽调整。 */
  const width = ref(readWidth())
  /** 最近打开过的应用 ID，最新的在前。 */
  const recent = ref<string[]>(readRecent())
  /** 管理器返回的完整应用列表（权威来源，本地不落库）。 */
  const apps = ref<AppSummary[]>([])
  /** 列表是否在加载中。 */
  const loadingApps = ref(false)
  /** 列表降级原因（管理器不可用 / 格式无法识别），正常时为空。 */
  const appsMessage = ref('')

  /** iframe 的地址。用相对路径，本地开发与生产同源都能命中。 */
  const url = computed(() => (appId.value ? `/apps/${appId.value}/` : ''))

  /** 是否有可切换的历史应用。 */
  const hasRecent = computed(() => recent.value.length > 0)

  /**
   * 记住一个打开过的应用。
   *
   * **顺序必须稳定**：已经存在就不动，新应用追加到末尾。
   * 早期版本把刚点的应用挪到最前，结果是每点一次标签就整体重排，
   * 手刚移过去按钮已经跑到别的位置了。
   */
  function remember(id: string): void {
    if (!APP_ID_PATTERN.test(id)) return
    if (recent.value.includes(id)) return
    const next = [...recent.value, id]
    // 超出上限时丢最早的那个，而不是刚加进来的
    while (next.length > MAX_RECENT) next.shift()
    recent.value = next
    persist(RECENT_KEY, JSON.stringify(next))
  }

  /**
   * 取应用的可读名字。列表里没有（还没加载出来或已被删）就退回 ID，
   * 至少让用户看到能对上的标识，但界面上优先用名字而不是 ID。
   */
  function nameOf(id: string): string {
    const hit = apps.value.find((item) => item.app_id === id)
    return hit && hit.name ? hit.name : id
  }

  /** 应用图标地址：每个应用都自带 icon.svg（内置技能强制要求）。 */
  function iconOf(id: string): string {
    return `/apps/${id}/icon.svg`
  }

  /** 从最近列表里移除一个应用（顶部标签的关闭按钮）。 */
  function forget(id: string): void {
    recent.value = recent.value.filter((item) => item !== id)
    persist(RECENT_KEY, JSON.stringify(recent.value))
    // 关掉的正好是当前应用，就退回列表，避免 iframe 停在一个已移除的项上
    if (appId.value === id) appId.value = ''
  }

  /** 打开面板并切到指定应用。 */
  function show(id: string): void {
    const trimmed = id.trim()
    if (!APP_ID_PATTERN.test(trimmed)) return
    appId.value = trimmed
    open.value = true
    remember(trimmed)
  }

  /** 关闭面板；保留 appId，下次打开还是同一个应用。 */
  function close(): void {
    open.value = false
  }

  /** 切换面板显隐。 */
  function toggle(): void {
    open.value = !open.value
  }

  /** 设置宽度并持久化，自动夹在允许区间内。 */
  function setWidth(px: number): void {
    const next = Math.min(MAX_WIDTH, Math.max(MIN_WIDTH, Math.round(px)))
    width.value = next
    persist(WIDTH_KEY, String(next))
  }

  /** 从对话正文里扫出应用链接并记入最近列表（不切换当前应用）。 */
  function scan(texts: string[]): void {
    for (const text of texts) {
      for (const id of extractAppIDs(text)) remember(id)
    }
  }

  /**
   * 向管理器拉取应用列表。
   * 打开面板时调用一次；失败只记 message，不弹错——面板是可选功能。
   */
  async function loadApps(): Promise<void> {
    loadingApps.value = true
    appsMessage.value = ''
    try {
      const data = await listApps()
      // 服务端约定 items 一定是数组，这里再兜一层：解析改动不至于让面板整块崩掉
      apps.value = Array.isArray(data.items) ? data.items : []
      appsMessage.value = data.message ?? ''
    } catch {
      appsMessage.value = '应用列表加载失败，请稍后重试'
    } finally {
      loadingApps.value = false
    }
  }

  /** 清空最近列表（换账号或用户主动清理时用）。 */
  function clear(): void {
    recent.value = []
    appId.value = ''
    open.value = false
    persist(RECENT_KEY, '[]')
  }

  return {
    open,
    appId,
    width,
    recent,
    apps,
    loadingApps,
    appsMessage,
    url,
    hasRecent,
    nameOf,
    iconOf,
    forget,
    show,
    close,
    toggle,
    setWidth,
    scan,
    loadApps,
    clear,
  }
})
