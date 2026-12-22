<script setup lang="ts">
/**
 * 右侧应用面板：用 iframe 打开 deepapps 部署的 AI 应用。
 *
 * 关键取舍：iframe 的 sandbox **只给 allow-scripts / allow-forms**，
 * 不给 allow-same-origin。因为应用与 PWA 同源，一旦同时给了 allow-same-origin，
 * 应用里的脚本可以移除 sandbox 再刷新，等于拿到同源权限——能读 localStorage、
 * 能用用户的 Cookie 调 /api/v1/c/*。详见 AGENTS.md 7.2.11。
 */
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  AppstoreOutlined,
  ArrowLeftOutlined,
  PlusOutlined,
  CloseOutlined,
  ExportOutlined,
  FullscreenExitOutlined,
  FullscreenOutlined,
  ReloadOutlined,
} from '@ant-design/icons-vue'
import { useAppPanelStore } from '@/stores/appPanel'
import { deleteApp, renameApp } from '@/services/apps'
import { Modal, message } from 'ant-design-vue'

const panel = useAppPanelStore()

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
const panelTitle = computed(() => (panel.appId ? panel.nameOf(panel.appId) : '应用面板'))

/** 当前 iframe 地址；没有选中应用时为空。 */
const frameSrc = computed(() => panel.url)

/** 记住的应用 ID 列表，用于顶部切换。 */
const tabs = computed(() => panel.recent)

/**
 * 图标加载失败时把 img 藏掉，露出容器里的默认图标。
 * 老应用的 icon.svg 可能不存在，破图比没有图标更难看。
 */
function hideIcon(event: Event): void {
  const img = event.target as HTMLImageElement
  img.style.display = 'none'
}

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

/** 右键菜单：作用于某个应用图标的浮层。 */
const menu = reactive<{ open: boolean; appId: string; name: string; x: number; y: number }>({
  open: false,
  appId: '',
  name: '',
  x: 0,
  y: 0,
})

/** 右键在某个应用上：记录位置并弹出菜单（贴边时向内收，避免出界）。 */
function openMenu(event: MouseEvent, app: { app_id: string; name: string }): void {
  event.preventDefault()
  menu.appId = app.app_id
  menu.name = app.name
  menu.open = true
  // 菜单约 150×120，超出视口就往回挪
  menu.x = Math.min(event.clientX, window.innerWidth - 160)
  menu.y = Math.min(event.clientY, window.innerHeight - 130)
}

/** 关掉右键菜单。 */
function closeMenu(): void {
  menu.open = false
}

/** 菜单：打开。 */
function menuOpen(): void {
  if (menu.appId) panel.show(menu.appId)
  closeMenu()
}

/**
 * 菜单：重命名。
 * 改的是小橘里的显示名（deepapps 没有改名能力），所以提示里说清楚。
 */
async function menuRename(): Promise<void> {
  const appId = menu.appId
  const current = menu.name
  closeMenu()
  const next = window.prompt('新的显示名（只影响小橘里显示的名字，留空恢复原名）', current)
  if (next === null) return
  const name = next.trim()
  if (name === current) return
  try {
    await renameApp(appId, name)
    await panel.loadApps()
    message.success(name ? '已重命名' : '已恢复原名')
  } catch {
    message.error('重命名失败')
  }
}

/** 菜单：删除（不可恢复，必须确认）。 */
async function menuDelete(): Promise<void> {
  const appId = menu.appId
  const name = menu.name
  closeMenu()
  // Modal.confirm 返回的是控制器不是 Promise，必须包一层
  const confirmed = await new Promise<boolean>((resolve) => {
    Modal.confirm({
      title: `删除「${name}」？`,
      content: '容器、数据卷、镜像和源码都会一起删掉，无法恢复。',
      okText: '删除',
      okType: 'danger',
      cancelText: '取消',
      onOk: () => resolve(true),
      onCancel: () => resolve(false),
    })
  })
  if (!confirmed) return
  try {
    await deleteApp(appId)
    panel.forget(appId)
    await panel.loadApps()
    message.success('已删除')
    if (panel.appId === appId) backToList()
  } catch {
    message.error('删除失败')
  }
}

/** 从应用回到列表：清掉当前应用，面板重新展示「我的应用」。 */
function backToList(): void {
  panel.appId = ''
}

// 切换应用后重建 iframe
watch(
  () => panel.appId,
  () => reload(),
)

// 标签栏只放「用户打开过的应用」：不再从对话正文里扫 /apps/<id> 自动塞进来，
// 否则聊几句就会堆一排没打开过的应用，反而不好找。

/** Esc 关闭右键菜单，和桌面习惯一致。 */
function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') closeMenu()
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('message', onMessage)
  // 面板一打开就向 deepapps 要一次列表，用户不用手动刷新
  void panel.loadApps()
})

onBeforeUnmount(() => {
  window.removeEventListener('message', onMessage)
  window.removeEventListener('keydown', onKeydown)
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
      <div v-for="id in tabs" :key="id" class="panel-tab" :class="{ active: id === panel.appId }">
        <button type="button" class="panel-tab-main" :title="panel.nameOf(id)" @click="panel.show(id)">
          <img class="panel-tab-icon" :src="panel.iconOf(id)" alt="" @error="hideIcon" />
          <span class="panel-tab-name">{{ panel.nameOf(id) }}</span>
        </button>
        <button
          type="button"
          class="panel-tab-close"
          :aria-label="`关闭 ${panel.nameOf(id)}`"
          @click.stop="panel.forget(id)"
        >
          <CloseOutlined />
        </button>
      </div>
      <a-tooltip title="打开应用列表" placement="bottom">
        <button type="button" class="panel-tab-add" aria-label="打开应用列表" @click="backToList">
          <PlusOutlined />
        </button>
      </a-tooltip>
    </nav>

    <div class="panel-body">
      <div v-if="!panel.appId" class="panel-empty" :class="{ 'is-list': panel.apps.length > 0 }">
        <template v-if="panel.apps.length">
          <p class="empty-title">我的应用</p>
          <ul class="app-grid">
            <li v-for="app in panel.apps" :key="app.app_id">
              <button
                type="button"
                class="app-tile"
                :title="`${app.name} · ${statusText(app.status)}`"
                @click="panel.show(app.app_id)"
                @contextmenu="openMenu($event, app)"
              >
                <span class="app-tile-icon" :class="`is-${app.status || 'unknown'}`">
                  <img :src="panel.iconOf(app.app_id)" alt="" @error="hideIcon" />
                  <span v-if="app.status === 'stopped'" class="app-tile-badge">已停止</span>
                </span>
                <span class="app-tile-name">{{ app.name }}</span>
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
    <!-- 右键菜单：点空白处或按 Esc 关闭 -->
    <div v-if="menu.open" class="app-menu-mask" @click="closeMenu" @contextmenu.prevent="closeMenu" />
    <div
      v-if="menu.open"
      class="app-menu"
      :style="{ left: `${menu.x}px`, top: `${menu.y}px` }"
      role="menu"
    >
      <button type="button" class="app-menu-item" role="menuitem" @click="menuOpen">打开</button>
      <button type="button" class="app-menu-item" role="menuitem" @click="menuRename">重命名</button>
      <button type="button" class="app-menu-item is-danger" role="menuitem" @click="menuDelete">删除</button>
    </div>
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

/* 右键菜单：铺一层透明遮罩接住外部点击，菜单本身定位到光标处 */
.app-menu-mask {
  position: fixed;
  inset: 0;
  z-index: 40;
}

.app-menu {
  position: fixed;
  z-index: 41;
  min-width: 132px;
  padding: 5px;
  border: 1px solid var(--dt-line);
  border-radius: 10px;
  background: var(--dt-surface);
  box-shadow: var(--dt-shadow-pop);
}

.app-menu-item {
  display: block;
  width: 100%;
  padding: 8px 10px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--dt-text);
  font-size: 13px;
  text-align: left;
  cursor: pointer;
}

.app-menu-item:hover {
  background: var(--dt-hover);
}

.app-menu-item.is-danger {
  color: var(--dt-danger-text);
}

.app-menu-item.is-danger:hover {
  background: var(--dt-danger-soft);
}

.panel-tabs {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 6px 12px;
  overflow-x: auto;
  border-bottom: 1px solid var(--dt-line-soft);
  background: var(--dt-bg);
  scrollbar-width: none;
}

.panel-tabs::-webkit-scrollbar {
  display: none;
}

/* 一个标签 ＝ 图标 + 名字 + 关闭；关闭只在悬停/选中时出现，平时不喧宾夺主 */
.panel-tab {
  display: flex;
  align-items: center;
  flex: 0 0 auto;
  max-width: 190px;
  height: 30px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  transition: background 0.15s ease, border-color 0.15s ease;
}

.panel-tab:hover {
  background: var(--dt-hover);
}

.panel-tab.active {
  border-color: var(--dt-line);
  background: var(--dt-surface);
  box-shadow: var(--dt-shadow-card);
}

.panel-tab-main {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  height: 100%;
  padding: 0 2px 0 9px;
  border: 0;
  background: transparent;
  color: var(--dt-text-muted);
  font-size: 13px;
  cursor: pointer;
}

.panel-tab.active .panel-tab-main {
  color: var(--dt-text);
  font-weight: 550;
}

.panel-tab-icon {
  width: 16px;
  height: 16px;
  flex: 0 0 auto;
  border-radius: 4px;
  object-fit: contain;
}

.panel-tab-name {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.panel-tab-close {
  display: grid;
  place-items: center;
  width: 18px;
  height: 18px;
  margin-right: 6px;
  flex: 0 0 auto;
  border: 0;
  border-radius: 50%;
  background: transparent;
  color: var(--dt-text-faint);
  font-size: 9px;
  cursor: pointer;
  opacity: 0;
  transition: opacity 0.15s ease, background 0.15s ease, color 0.15s ease;
}

/* 悬停时才露出来：常驻一排 × 会让整条看起来像工具栏 */
.panel-tab:hover .panel-tab-close,
.panel-tab.active .panel-tab-close {
  opacity: 1;
}

.panel-tab-close:hover {
  background: var(--dt-line);
  color: var(--dt-text);
}

/* 标签栏末尾的「+」：回到应用列表挑下一个要打开的应用 */
.panel-tab-add {
  display: grid;
  place-items: center;
  flex: 0 0 auto;
  width: 26px;
  height: 26px;
  margin-left: 2px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--dt-text-faint);
  font-size: 11px;
  cursor: pointer;
  transition: background 0.15s ease, color 0.15s ease;
}

.panel-tab-add:hover {
  background: var(--dt-hover);
  color: var(--dt-text);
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
  overscroll-behavior: contain;
}

/* 桌面网格：一行多列，图标在上、名字在下，接近 Windows 桌面的观感 */
.app-grid {
  list-style: none;
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(88px, 1fr));
  gap: 6px;
  width: 100%;
  margin: 10px 0 0;
  padding: 0;
}

.app-tile {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 14px 6px 10px;
  border: 1px solid transparent;
  border-radius: var(--dt-radius-card);
  background: transparent;
  color: var(--dt-text);
  cursor: pointer;
  transition: background 0.15s ease, border-color 0.15s ease;
}

.app-tile:hover {
  background: var(--dt-hover);
  border-color: var(--dt-line);
}

.app-tile:focus-visible {
  outline: 2px solid var(--dt-focus-ring);
  outline-offset: 2px;
}

/* 图标底板：应用自带 icon.svg；加载失败时露出这里的默认图标 */
.app-tile-icon {
  position: relative;
  display: grid;
  place-items: center;
  width: 48px;
  height: 48px;
  border-radius: 12px;
  background: var(--dt-brand-soft);
  color: var(--dt-brand);
  font-size: 20px;
  overflow: hidden;
  box-shadow: var(--dt-shadow-card);
}

.app-tile-icon::before {
  content: '▦';
  position: absolute;
  color: var(--dt-text-faint);
}

.app-tile-icon img {
  position: relative;
  width: 100%;
  height: 100%;
  object-fit: contain;
}

/* 停掉的应用整体压暗，一眼能看出没在跑 */
.app-tile-icon.is-stopped img {
  filter: grayscale(1);
  opacity: 0.45;
}

.app-tile-badge {
  position: absolute;
  right: 0;
  bottom: 0;
  left: 0;
  padding: 1px 0;
  background: color-mix(in srgb, var(--dt-text) 62%, transparent);
  color: #fff;
  font-size: 9px;
  line-height: 1.3;
  text-align: center;
}

.app-tile-name {
  max-width: 100%;
  overflow: hidden;
  color: var(--dt-text);
  font-size: 12.5px;
  line-height: 1.35;
  text-align: center;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  word-break: break-all;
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
