<script setup lang="ts">
/**
 * 右侧应用面板：用 iframe 打开 deepapps 部署的 AI 应用。
 *
 * 关键取舍：iframe 的 sandbox **只给 allow-scripts / allow-forms**，
 * 不给 allow-same-origin。因为应用与 PWA 同源，一旦同时给了 allow-same-origin，
 * 应用里的脚本可以移除 sandbox 再刷新，等于拿到同源权限——能读 localStorage、
 * 能用用户的 Cookie 调 /api/v1/c/*。详见 AGENTS.md 7.2.11。
 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  AppstoreOutlined,
  ArrowLeftOutlined,
  CloseOutlined,
  ExportOutlined,
  FullscreenExitOutlined,
  FullscreenOutlined,
  ReloadOutlined,
} from '@ant-design/icons-vue'
import { useAppPanelStore } from '@/stores/appPanel'
import { useChatStore } from '@/stores/chat'

const panel = useAppPanelStore()
const chat = useChatStore()

/** iframe 是否还在加载（首帧或切换应用后）。 */
const loading = ref(false)
/** 加载超过 12 秒后提示「可能很慢」，避免用户对着白屏干等。 */
const slow = ref(false)
/** 是否全屏展示（覆盖整个视口）。 */
const expanded = ref(false)
/** 手动输入的应用 ID / 链接。 */
const manualInput = ref('')
/** iframe 的 key：改它就强制重建 iframe，实现「刷新应用」。 */
const frameKey = ref(0)
/** iframe 元素引用，用于 postMessage 主题。 */
const frameRef = ref<HTMLIFrameElement | null>(null)
/** 慢加载提示的定时器句柄。 */
let slowTimer: number | undefined

/** 标题：选中的应用 ID；没选就显示面板名。 */
const panelTitle = computed(() => (panel.appId ? panel.appId : '应用面板'))

/** 当前 iframe 地址；没有选中应用时为空。 */
const frameSrc = computed(() => panel.url)

/** 记住的应用 ID 列表，用于顶部切换。 */
const tabs = computed(() => panel.recent)

/** 重置加载态并重建 iframe。 */
function reload(): void {
  if (!panel.appId) return
  loading.value = true
  slow.value = false
  frameKey.value += 1
  window.clearTimeout(slowTimer)
  slowTimer = window.setTimeout(() => {
    slow.value = true
  }, 12000)
}

/** iframe 触发 load：首帧到了，关掉骨架屏并把主题推过去。 */
function onFrameLoad(): void {
  window.clearTimeout(slowTimer)
  loading.value = false
  slow.value = false
  postTheme()
}

/**
 * 把当前深浅色模式推给应用。
 * 应用是 AI 写的，默认多为浅色；不给主题的话深色下会刺眼。
 */
function postTheme(): void {
  const frame = frameRef.value
  if (!frame?.contentWindow) return
  const mode = window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
  frame.contentWindow.postMessage({ source: 'deeptalk-host', type: 'theme', mode }, '*')
}

/** 接收来自应用的握手消息（应用可选实现，不实现也不影响使用）。 */
function onMessage(event: MessageEvent): void {
  const data = event.data as { source?: string; type?: string } | null
  if (!data || data.source !== 'deeptalk-app') return
  if (data.type === 'ready') {
    window.clearTimeout(slowTimer)
    loading.value = false
    slow.value = false
  }
}

/** 在新标签页打开当前应用（iframe 被站点拒绝嵌入时的兜底）。 */
function openExternal(): void {
  if (!panel.appId) return
  window.open(panel.url, '_blank', 'noopener,noreferrer')
}

/** 打开手动输入的应用：允许直接粘贴完整链接或只粘贴 ID。 */
function openManual(): void {
  const raw = manualInput.value.trim()
  if (!raw) return
  // 粘贴整条链接时只取 /apps/<id> 里的 id
  const matched = /\/apps\/([A-Za-z0-9_-]{2,64})/.exec(raw)
  const id = matched ? matched[1] : raw
  panel.show(id)
  manualInput.value = ''
}

/** 把管理器返回的英文状态翻成人话；认不出来就原样显示。 */
function statusText(status: string): string {
  switch (status) {
    case 'running':
      return '运行中'
    case 'building':
      return '构建中'
    case 'starting':
      return '启动中'
    case 'stopped':
      return '已停止'
    case 'failed':
      return '失败'
    case 'recycled':
      return '已回收'
    case '':
      return '未知'
    default:
      return status
  }
}

/** 左边缘拖拽改变宽度；向左拖变宽。 */
function startResize(event: PointerEvent): void {
  event.preventDefault()
  const startX = event.clientX
  const startWidth = panel.width
  const onMove = (moveEvent: PointerEvent): void => {
    panel.setWidth(startWidth + (startX - moveEvent.clientX))
  }
  const onUp = (): void => {
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onUp)
  }
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
}

// 打开面板时**不**自动进入某个应用：先给用户看应用列表，点哪个才进哪个。
// 之前这里会自动打开最近用过的应用，结果点开面板就直接跳进上次那个，
// 想看别的应用还得先找切换入口。

/** 从应用回到列表：清掉当前应用，面板重新展示「我的应用」。 */
function backToList(): void {
  panel.appId = ''
}

// 切换应用后重建 iframe
watch(
  () => panel.appId,
  () => reload(),
)

// 对话里出现 /apps/<id> 链接时自动收进切换条：模型部署完就会带上地址
watch(
  () => chat.messages.length,
  () => {
    const texts = chat.messages.map((item) => item.content ?? '')
    panel.scan(texts)
  },
  { immediate: true },
)

onMounted(() => {
  window.addEventListener('message', onMessage)
  // 面板一打开就向 deepapps 要一次列表，用户不用手动刷新
  void panel.loadApps()
})

onBeforeUnmount(() => {
  window.removeEventListener('message', onMessage)
  window.clearTimeout(slowTimer)
})
</script>

<template>
  <aside class="app-panel" :class="{ 'is-expanded': expanded }" aria-label="应用面板">
    <header class="panel-head">
      <span class="panel-badge" aria-hidden="true"><AppstoreOutlined /></span>
      <div class="panel-heading">
        <span class="panel-title">{{ panelTitle }}</span>
        <span class="panel-sub">{{ panel.appId ? '沙箱容器' : '还没有选择应用' }}</span>
      </div>
      <div class="panel-actions">
        <a-tooltip v-if="panel.appId" title="返回应用列表" placement="bottom">
          <button type="button" class="panel-btn" aria-label="返回应用列表" @click="backToList">
            <ArrowLeftOutlined />
          </button>
        </a-tooltip>
        <a-tooltip title="刷新应用" placement="bottom">
          <button type="button" class="panel-btn" aria-label="刷新应用" :disabled="!panel.appId" @click="reload">
            <ReloadOutlined />
          </button>
        </a-tooltip>
        <a-tooltip title="在新标签打开" placement="bottom">
          <button type="button" class="panel-btn" aria-label="在新标签打开" :disabled="!panel.appId" @click="openExternal">
            <ExportOutlined />
          </button>
        </a-tooltip>
        <a-tooltip :title="expanded ? '退出全屏' : '全屏'" placement="bottom">
          <button type="button" class="panel-btn" aria-label="切换全屏" @click="expanded = !expanded">
            <FullscreenExitOutlined v-if="expanded" />
            <FullscreenOutlined v-else />
          </button>
        </a-tooltip>
        <a-tooltip title="关闭面板" placement="bottom">
          <button type="button" class="panel-btn" aria-label="关闭应用面板" @click="panel.close()">
            <CloseOutlined />
          </button>
        </a-tooltip>
      </div>
    </header>

    <nav v-if="tabs.length" class="panel-tabs" aria-label="最近应用">
      <button
        v-for="id in tabs"
        :key="id"
        type="button"
        class="panel-tab"
        :class="{ active: id === panel.appId }"
        :title="id"
        @click="panel.show(id)"
      >
        {{ id }}
      </button>
    </nav>

    <div class="panel-body">
      <div v-if="!panel.appId" class="panel-empty" :class="{ 'is-list': panel.apps.length > 0 }">
        <template v-if="panel.apps.length">
          <p class="empty-title">我的应用</p>
          <ul class="app-list">
            <li v-for="app in panel.apps" :key="app.app_id">
              <button type="button" class="app-row" @click="panel.show(app.app_id)">
                <span class="app-dot" :class="app.status || 'unknown'" aria-hidden="true" />
                <span class="app-name">{{ app.name }}</span>
                <span class="app-meta">{{ statusText(app.status) }}</span>
              </button>
            </li>
          </ul>
        </template>

        <template v-else>
          <AppstoreOutlined class="empty-icon" />
          <p class="empty-title">这里跑 AI 做出来的应用</p>
          <p class="empty-desc">
            在对话里让小橘做一个，比如「做一个番茄钟」。部署完成后地址会自动出现在这里，也可以直接粘贴应用 ID。
          </p>
          <p v-if="panel.loadingApps" class="empty-desc">正在读取应用列表…</p>
          <p v-else-if="panel.appsMessage" class="empty-desc">{{ panel.appsMessage }}</p>
          <div class="empty-form">
            <a-input
              v-model:value="manualInput"
              placeholder="应用 ID 或链接"
              allow-clear
              @press-enter="openManual"
            />
            <a-button type="primary" @click="openManual">打开</a-button>
          </div>
        </template>
      </div>

      <div v-else class="frame-wrap">
        <div v-if="loading" class="frame-loading">
          <a-skeleton active :paragraph="{ rows: 4 }" />
        </div>
        <iframe
          ref="frameRef"
          :key="frameKey"
          class="frame"
          :src="frameSrc"
          sandbox="allow-scripts allow-forms"
          referrerpolicy="no-referrer"
          loading="lazy"
          @load="onFrameLoad"
        />
        <div v-if="slow" class="frame-slow">
          应用加载较慢，可能在启动容器。
          <button type="button" class="link-btn" @click="openExternal">在新标签打开</button>
        </div>
      </div>
    </div>

    <div class="panel-resizer" aria-hidden="true" @pointerdown="startResize" />
  </aside>
</template>

<style scoped>
.app-panel {
  /* 桌面端是第三栏：不收缩，宽度由 store 控制 */
  position: relative;
  display: flex;
  flex-direction: column;
  flex: 0 0 auto;
  width: v-bind('panel.width + "px"');
  min-width: 0;
  height: 100%;
  border-left: 1px solid var(--dt-line);
  background: var(--dt-surface);
}

.app-panel.is-expanded {
  /* 全屏：盖住整个视口，移动端也走这一套 */
  position: fixed;
  inset: 0;
  z-index: 60;
  width: 100%;
  border-left: none;
}

.panel-head {
  display: flex;
  align-items: center;
  gap: 10px;
  flex: 0 0 auto;
  height: var(--dt-chat-topbar);
  padding: 0 10px 0 14px;
  border-bottom: 1px solid var(--dt-line);
}

.panel-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  border-radius: var(--dt-radius-button);
  color: var(--dt-brand);
  background: var(--dt-brand-soft);
  font-size: 14px;
}

.panel-heading {
  display: flex;
  flex-direction: column;
  min-width: 0;
  flex: 1;
}

.panel-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--dt-text);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.panel-sub {
  font-size: 11px;
  color: var(--dt-text-faint);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.panel-actions {
  display: flex;
  align-items: center;
  gap: 2px;
}

.panel-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border: none;
  border-radius: var(--dt-radius-button);
  background: transparent;
  color: var(--dt-text-muted);
  cursor: pointer;
  font-size: 14px;
  transition: background 0.15s ease, color 0.15s ease;
}

.panel-btn:hover:not(:disabled) {
  background: var(--dt-hover);
  color: var(--dt-text);
}

.panel-btn:disabled {
  color: var(--dt-text-disabled);
  cursor: not-allowed;
}

.panel-tabs {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: 0 0 auto;
  padding: 8px 12px;
  overflow-x: auto;
  border-bottom: 1px solid var(--dt-line-soft);
  scrollbar-width: none;
}

.panel-tabs::-webkit-scrollbar {
  display: none;
}

.panel-tab {
  flex: 0 0 auto;
  max-width: 140px;
  padding: 4px 10px;
  border: 1px solid var(--dt-line);
  border-radius: 999px;
  background: transparent;
  color: var(--dt-text-secondary);
  font-size: 12px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  cursor: pointer;
  transition: all 0.15s ease;
}

.panel-tab:hover {
  color: var(--dt-text);
  border-color: var(--dt-brand);
}

.panel-tab.active {
  color: var(--dt-brand);
  border-color: var(--dt-brand);
  background: var(--dt-brand-soft);
}

.panel-body {
  position: relative;
  flex: 1;
  min-height: 0;
  overflow: hidden;
}

.frame-wrap {
  position: relative;
  width: 100%;
  height: 100%;
}

.frame {
  display: block;
  width: 100%;
  height: 100%;
  border: none;
  background: var(--dt-bg);
}

.frame-loading {
  position: absolute;
  inset: 0;
  z-index: 2;
  padding: 18px;
  background: var(--dt-surface);
}

.frame-slow {
  position: absolute;
  left: 12px;
  right: 12px;
  bottom: 12px;
  z-index: 3;
  padding: 8px 12px;
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-button);
  background: var(--dt-surface);
  box-shadow: var(--dt-shadow-float);
  color: var(--dt-text-secondary);
  font-size: 12px;
  text-align: center;
}

.link-btn {
  border: none;
  background: transparent;
  color: var(--dt-brand);
  cursor: pointer;
  font-size: 12px;
  padding: 0 2px;
}

.panel-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  height: 100%;
  padding: 24px;
  text-align: center;
}

.empty-icon {
  font-size: 28px;
  color: var(--dt-text-faint);
}

.empty-title {
  margin: 4px 0 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--dt-text);
}

.empty-desc {
  margin: 0;
  max-width: 300px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--dt-text-muted);
}

.empty-form {
  display: flex;
  gap: 8px;
  margin-top: 8px;
  width: 100%;
  max-width: 320px;
}

/* 有应用时改成列表布局：从顶部排，可滚动 */
.panel-empty.is-list {
  align-items: stretch;
  justify-content: flex-start;
  text-align: left;
  overflow-y: auto;
}

.app-list {
  list-style: none;
  margin: 8px 0 0;
  padding: 0;
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.app-row {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 9px 10px;
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-button);
  background: transparent;
  color: var(--dt-text);
  font-size: 13px;
  cursor: pointer;
  text-align: left;
  transition: border-color 0.15s ease, background 0.15s ease;
}

.app-row:hover {
  border-color: var(--dt-brand);
  background: var(--dt-brand-softer);
}

/* 状态点：绿=运行中、灰=停止、红=失败，其余用中性色 */
.app-dot {
  flex: 0 0 auto;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--dt-text-faint);
}

.app-dot.running {
  background: var(--dt-brand);
}

.app-dot.failed {
  background: var(--dt-danger);
}

.app-name {
  flex: 1;
  min-width: 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.app-meta {
  flex: 0 0 auto;
  font-size: 11px;
  color: var(--dt-text-faint);
}

.panel-resizer {
  /* 左边缘 5px 热区，桌面端可拖拽改宽 */
  position: absolute;
  top: 0;
  left: -2px;
  width: 5px;
  height: 100%;
  cursor: col-resize;
  z-index: 4;
}

.app-panel.is-expanded .panel-resizer {
  display: none;
}

/* 窄屏与移动端：面板浮层铺满，不参与分栏 */
@media (max-width: 1023px) {
  .app-panel {
    position: fixed;
    inset: 0;
    z-index: 60;
    width: 100%;
    border-left: none;
  }

  /* 刘海屏 / 手势条：全屏浮层必须自己让出安全区，否则头部被状态栏遮住 */
  .panel-head {
    height: calc(var(--dt-chat-topbar) + env(safe-area-inset-top));
    padding-top: env(safe-area-inset-top);
  }

  .panel-body {
    padding-bottom: env(safe-area-inset-bottom);
  }

  .panel-resizer {
    display: none;
  }
}
</style>
