<script setup lang="ts">
/**
 * 对话侧栏：新建、搜索、按今天/7 天/30 天分组的历史、用量与账号。
 * 1024 以下折叠为 64px 图标条；768 以下变为抽屉式覆盖层。
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { message, Modal } from 'ant-design-vue'
import {
  BulbOutlined,
  ApiOutlined,
  ClockCircleOutlined,
  DatabaseOutlined,
  FileZipOutlined,
  DeleteOutlined,
  EditOutlined,
  LogoutOutlined,
  MenuFoldOutlined,
  MenuUnfoldOutlined,
  LoadingOutlined,
  MessageOutlined,
  MobileOutlined,
  MoreOutlined,
  PlusOutlined,
  SearchOutlined,
  UserOutlined,
} from '@ant-design/icons-vue'
import { BrandMark, formatDate, planLabel } from '@deeptalk/shared'
import type { Conversation } from '@deeptalk/shared'
import { useAppStore } from '@/stores/app'
import { useChatStore } from '@/stores/chat'
import { usePwaInstall } from '@/composables/usePwaInstall'
import { useUserStore } from '@/stores/user'
import BrandBlock from '@/components/base/BrandBlock.vue'
import UsageCard from '@/components/business/UsageCard.vue'
import AccountSettingsModal from '@/components/business/AccountSettingsModal.vue'

const app = useAppStore()
const chat = useChatStore()
const userStore = useUserStore()
const router = useRouter()
const route = useRoute()
const { available: installAvailable, install: installApp } = usePwaInstall()

/** 搜索关键词，300ms 防抖后请求服务端。 */
const keyword = ref(chat.searchKeyword)
const searchRef = ref<{ focus: () => void } | null>(null)
let searchTimer: ReturnType<typeof setTimeout> | null = null

/** 重命名弹窗状态。 */
const renameOpen = ref(false)
const renameTarget = ref<Conversation | null>(null)
const renameTitle = ref('')
const renaming = ref(false)
/** 账号弹窗。 */
const accountOpen = ref(false)

/**
 * 悬停展开状态：桌面端侧栏被收起时，鼠标移到左侧窄条上临时展开完整菜单。
 * 只影响显示，不改变用户的「收起」偏好，移开后自动收回。
 */
const hoverExpanded = ref(false)
/** 离开侧栏后的延迟收起定时器；快速划入划出时用来防抖。 */
let hoverTimer: ReturnType<typeof setTimeout> | null = null

/** 收起状态：用户偏好收起、非移动端、且当前没有悬停 */
const collapsed = computed(() => app.sidebarCollapsed && !app.isMobile && !hoverExpanded.value)

/** 鼠标进入侧栏：取消待执行的收起并展开。 */
function onSidebarEnter(): void {
  if (hoverTimer) {
    clearTimeout(hoverTimer)
    hoverTimer = null
  }
  if (app.sidebarCollapsed && !app.isMobile) hoverExpanded.value = true
}

/** 鼠标离开侧栏：延迟收起，避免沿边缘移动时反复闪动。 */
function onSidebarLeave(): void {
  if (!hoverExpanded.value) return
  if (hoverTimer) clearTimeout(hoverTimer)
  hoverTimer = setTimeout(() => {
    hoverExpanded.value = false
    hoverTimer = null
  }, 180)
}

/** 组件卸载时清理定时器，避免在已销毁的组件上改状态。 */
onBeforeUnmount(() => {
  if (hoverTimer) clearTimeout(hoverTimer)
})

// ---------- 移动端滑动手势 ----------
// 从左边缘向右滑拉出侧栏，在侧栏上向左滑收起；拖动过程跟随手指。

/** 侧栏根节点，用于读取宽度并写临时位移。 */
const asideRef = ref<HTMLElement | null>(null)
/** 边缘触发区宽度（px）：只有从屏幕最左侧这一带开始才算「拉出」手势。 */
const EDGE_ZONE = 28
/** 判定为横向滑动的最小位移；小于它视为点击或纵向滚动。 */
const SWIPE_SLOP = 8
/** 松手时判断是否算完成的位移比例（相对侧栏宽度）。 */
const COMMIT_RATIO = 0.35

/** 当前手势方向：none 未开始，open 拉出，close 收起。 */
let swipeMode: 'none' | 'open' | 'close' = 'none'
let startX = 0
let startY = 0
let startAt = 0
/** 最近一次移动的有效拖动距离（px，恒为正）；速度判定必须用它，不能用 transform 值。 */
let lastDistance = 0
let tracking = false
let axisLocked = false

/** 手势开始：根据抽屉状态与触点位置决定这次是拉出还是收起。 */
function onTouchStart(event: TouchEvent): void {
  if (!app.isMobile || event.touches.length !== 1) return
  const touch = event.touches[0]
  startX = touch.clientX
  startY = touch.clientY
  startAt = Date.now()
  lastDistance = 0
  axisLocked = false
  tracking = false
  if (!asideRef.value) return
  const box = asideRef.value.getBoundingClientRect()
  if (!app.mobileSidebarOpen) {
    // 抽屉关闭：只有从左侧边缘起手才算拉出
    swipeMode = touch.clientX <= EDGE_ZONE ? 'open' : 'none'
  } else {
    // 抽屉打开：从抽屉内部起手才算收起
    const inside = touch.clientX >= box.left && touch.clientX <= box.right
    swipeMode = inside ? 'close' : 'none'
  }
}

/** 手势移动：锁定横向后跟随手指位移，纵向滚动时立即放弃。 */
function onTouchMove(event: TouchEvent): void {
  if (swipeMode === 'none' || !asideRef.value || event.touches.length !== 1) return
  const touch = event.touches[0]
  const dx = touch.clientX - startX
  const dy = touch.clientY - startY
  if (!axisLocked) {
    if (Math.abs(dx) < SWIPE_SLOP && Math.abs(dy) < SWIPE_SLOP) return
    // 纵向意图更强：交给页面滚动，本次不再接管
    if (Math.abs(dy) > Math.abs(dx) * 1.2) {
      swipeMode = 'none'
      return
    }
    axisLocked = true
    tracking = true
    asideRef.value.style.transition = 'none'
  }
  const width = asideRef.value.offsetWidth || 280
  let offset: number
  if (swipeMode === 'open') {
    // 关闭态基线是 -width，向右拖最多到 0
    offset = Math.min(0, -width + Math.max(0, dx))
    lastDistance = Math.max(0, dx)
  } else {
    // 打开态基线是 0，向左拖为负
    offset = Math.min(0, dx)
    lastDistance = Math.max(0, -dx)
  }
  asideRef.value.style.transform = `translateX(${offset}px)`
}

/** 手势结束：按位移比例或快速滑动决定完成还是回弹。 */
function onTouchEnd(): void {
  const mode = swipeMode
  swipeMode = 'none'
  if (!tracking || !asideRef.value) {
    tracking = false
    return
  }
  tracking = false
  const width = asideRef.value.offsetWidth || 280
  const elapsed = Math.max(1, Date.now() - startAt)
  // 速度按实际拖动距离算，不能用 transform 的绝对值（那会把基线算进去）
  const velocity = lastDistance / elapsed
  // 位移够多，或者「快速一划」（位移不大但速度够快，且已拖出一点余量）
  const committed = lastDistance >= width * COMMIT_RATIO ||
    (velocity > 0.5 && lastDistance > SWIPE_SLOP * 3)
  asideRef.value.style.transition = ''
  asideRef.value.style.transform = ''
  if (!committed) return
  app.mobileSidebarOpen = mode === 'open'
}

onMounted(() => {
  document.addEventListener('touchstart', onTouchStart, { passive: true })
  document.addEventListener('touchmove', onTouchMove, { passive: true })
  document.addEventListener('touchend', onTouchEnd, { passive: true })
  document.addEventListener('touchcancel', onTouchEnd, { passive: true })
})

onBeforeUnmount(() => {
  document.removeEventListener('touchstart', onTouchStart)
  document.removeEventListener('touchmove', onTouchMove)
  document.removeEventListener('touchend', onTouchEnd)
  document.removeEventListener('touchcancel', onTouchEnd)
})
const user = computed(() => userStore.user)
const usage = computed(() => userStore.usage)
const currentId = computed(() => chat.current?.id ?? 0)

/** 批量管理模式：进入后每行出现复选框，底部出现删除条。 */
const selecting = ref(false)
const selectedIds = ref<number[]>([])
const deletingBatch = ref(false)

/** 进入/退出批量模式；退出时清空已选。 */
function toggleSelecting(): void {
  selecting.value = !selecting.value
  if (!selecting.value) selectedIds.value = []
}

/** 勾选/取消一条会话。 */
function toggleSelected(id: number): void {
  const index = selectedIds.value.indexOf(id)
  if (index >= 0) selectedIds.value.splice(index, 1)
  else selectedIds.value.push(id)
}

/** 当前分组里是否已全选。 */
function groupAllSelected(items: Conversation[]): boolean {
  return items.length > 0 && items.every((item) => selectedIds.value.includes(item.id))
}

/** 选中/取消整组。 */
function toggleGroup(items: Conversation[]): void {
  const all = groupAllSelected(items)
  for (const item of items) {
    const index = selectedIds.value.indexOf(item.id)
    if (all && index >= 0) selectedIds.value.splice(index, 1)
    if (!all && index < 0) selectedIds.value.push(item.id)
  }
}

/** 批量删除：确认后一次删完。 */
async function confirmBatchDelete(): Promise<void> {
  const count = selectedIds.value.length
  if (!count) return
  const ok = await new Promise<boolean>((resolve) => {
    Modal.confirm({
      title: `删除选中的 ${count} 个对话？`,
      content: '对话与其中的消息会一并删除，无法恢复。',
      okText: '删除',
      cancelText: '取消',
      okButtonProps: { danger: true },
      onOk: () => resolve(true),
      onCancel: () => resolve(false),
    })
  })
  if (!ok) return
  deletingBatch.value = true
  try {
    const removed = await chat.deleteConversations([...selectedIds.value])
    message.success(`已删除 ${removed} 个对话`)
    selectedIds.value = []
    selecting.value = false
    if (!chat.current) await router.push({ name: 'chat-empty' })
  } catch (error) {
    message.error(error instanceof Error ? error.message : '删除失败')
  } finally {
    deletingBatch.value = false
  }
}

watch(keyword, (value) => {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    void chat.search(value)
  }, 300)
})

// 新建草稿会清空 store 的搜索词，侧栏输入框需要同步回空
watch(
  () => chat.searchKeyword,
  (value) => {
    if (value !== keyword.value) keyword.value = value
  },
)

onBeforeUnmount(() => {
  if (searchTimer) clearTimeout(searchTimer)
})

/** 新建对话并进入会话页。 */
async function newChat(): Promise<void> {
  chat.startNewDraft()
  app.closeMobileSidebar()
  await router.push({ name: 'chat-empty' })
}

/** 打开历史会话；其他会话的后台生成不会被打断。 */
async function openConversation(item: Conversation): Promise<void> {
  app.closeMobileSidebar()
  const ref = item.public_id || String(item.id)
  if (String(route.params.id) === ref) return
  await router.push({ name: 'chat-session', params: { id: ref } })
}

/** 展开侧栏并聚焦搜索框。 */
async function expandSearch(): Promise<void> {
  app.sidebarCollapsed = false
  await nextTick()
  searchRef.value?.focus()
}

/** 打开重命名弹窗。 */
function openRename(item: Conversation): void {
  renameTarget.value = item
  renameTitle.value = item.title
  renameOpen.value = true
}

/** 提交重命名。 */
async function submitRename(): Promise<void> {
  const target = renameTarget.value
  const title = renameTitle.value.trim()
  if (!target) return
  if (!title || title.length > 60) {
    message.warning('标题需为 1–60 个字符')
    return
  }
  renaming.value = true
  try {
    await chat.renameConversation(target.id, title)
    renameOpen.value = false
    message.success('已重命名')
  } catch {
    message.error('重命名失败，请稍后重试')
  } finally {
    renaming.value = false
  }
}

/** 删除会话（二次确认）。 */
function confirmDelete(item: Conversation): void {
  Modal.confirm({
    title: '删除这个对话？',
    content: `「${item.title}」及其消息将被永久删除，无法恢复。`,
    okText: '删除',
    okType: 'danger',
    cancelText: '取消',
    async onOk() {
      await chat.deleteConversation(item.id)
      if (String(route.params.id) === (item.public_id || String(item.id))) {
        await router.push({ name: 'chat-empty' })
      }
      message.success('对话已删除')
    },
  })
}

/** 会话更多操作。 */
function onItemMenu(info: { key: string }, item: Conversation): void {
  if (info.key === 'rename') openRename(item)
  if (info.key === 'delete') confirmDelete(item)
}

/** 账号菜单。 */
function onUserMenu(info: { key: string }): void {
  if (info.key === 'install') void installApp()
  if (info.key === 'account') accountOpen.value = true
  if (info.key === 'personal-mcp') void openPage('personal-mcp')
  if (info.key === 'personal-skills') void openPage('personal-skills')
  if (info.key === 'tasks') void openPage('tasks')
  if (info.key === 'memory') void openPage('memory')
  if (info.key === 'store') void openPage('store')
  if (info.key === 'logout') void logout()
}

/** 打开 MCP 管理、Skill 管理、定时任务管理或存储管理页；移动端先收起抽屉，避免遮挡新页面。 */
async function openPage(name: 'personal-mcp' | 'personal-skills' | 'tasks' | 'store' | 'memory'): Promise<void> {
  app.closeMobileSidebar()
  await router.push({ name })
}

/** 退出登录：先二次确认，避免误触掉线。 */
async function logout(): Promise<void> {
  const ok = await new Promise<boolean>((resolve) => {
    Modal.confirm({
      title: '退出登录',
      content: '退出后需要重新输入邮箱与密码，确定退出吗？',
      okText: '退出',
      cancelText: '取消',
      okButtonProps: { danger: true },
      onOk: () => resolve(true),
      onCancel: () => resolve(false),
    })
  })
  if (!ok) return
  await userStore.logout()
  chat.reset()
  app.closeMobileSidebar()
  await router.push({ name: 'login' })
}

/** 取会话标题首字符作为折叠态图标。 */
function titleInitial(title: string): string {
  return title.trim().slice(0, 1) || '话'
}

/** 会话时间提示。 */
function conversationTime(item: Conversation): string {
  return formatDate(item.updated_at)
}
</script>

<template>
  <aside
    ref="asideRef"
    class="chat-sidebar"
    :class="{ collapsed, mobile: app.isMobile, 'mobile-open': app.mobileSidebarOpen, 'hover-expanded': hoverExpanded }"
    aria-label="对话历史"
    @mouseenter="onSidebarEnter"
    @mouseleave="onSidebarLeave"
  >
    <div class="sidebar-head">
      <button v-if="collapsed" type="button" class="brand-mini" aria-label="展开侧栏" @click="app.toggleSidebar">
        <BrandMark :size="28" :radius="8" />
      </button>
      <BrandBlock v-else :size="30" subtitle="" />
      <button
        v-if="!collapsed"
        type="button"
        class="collapse-btn"
        :aria-label="app.isMobile ? '关闭侧栏' : '收起侧栏'"
        @click="app.toggleSidebar"
      >
        <MenuFoldOutlined v-if="!app.isMobile" />
        <MenuUnfoldOutlined v-else />
      </button>
    </div>

    <template v-if="!collapsed">
      <div class="sidebar-body">
        <button type="button" class="new-chat" @click="newChat">
          <PlusOutlined />
          <span class="new-label">新建对话</span>
          <kbd>Ctrl K</kbd>
        </button>

        <div class="search-row">
          <a-input
            ref="searchRef"
            v-model:value="keyword"
            class="search-input"
            placeholder="搜索对话"
            allow-clear
            aria-label="搜索对话"
          >
            <template #prefix>
              <SearchOutlined class="search-icon" />
            </template>
          </a-input>
          <button
            type="button"
            class="select-toggle"
            :class="{ active: selecting }"
            :aria-pressed="selecting"
            @click="toggleSelecting"
          >
            {{ selecting ? '完成' : '管理' }}
          </button>
        </div>

        <div class="history">
          <template v-if="chat.groupedConversations.length">
            <div v-for="group in chat.groupedConversations" :key="group.label" class="history-group">
              <div class="group-label">
                <span>{{ group.label }}</span>
                <button
                  v-if="selecting"
                  type="button"
                  class="group-select"
                  @click="toggleGroup(group.items)"
                >
                  {{ groupAllSelected(group.items) ? '取消全选' : '全选' }}
                </button>
              </div>
              <div
                v-for="item in group.items"
                :key="item.id"
                class="history-item"
                :class="{ active: currentId === item.id, selecting, picked: selectedIds.includes(item.id) }"
                role="button"
                tabindex="0"
                @click="selecting ? toggleSelected(item.id) : openConversation(item)"
                @keydown.enter="selecting ? toggleSelected(item.id) : openConversation(item)"
              >
                <span v-if="selecting" class="pick-box" :class="{ on: selectedIds.includes(item.id) }" aria-hidden="true">
                  <svg v-if="selectedIds.includes(item.id)" viewBox="0 0 16 16" width="10" height="10">
                    <path d="M2 8.5l3.4 3.4L14 3.6" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" />
                  </svg>
                </span>
                <LoadingOutlined v-if="chat.generatingIds.includes(item.id)" class="item-icon" spin />
                <MessageOutlined v-else class="item-icon" />
                <span class="item-title" :title="item.title">{{ item.title }}</span>
                <a-dropdown v-if="!selecting" :trigger="['click']" placement="bottomRight">
                  <button type="button" class="more" aria-label="会话操作" @click.stop>
                    <MoreOutlined />
                  </button>
                  <template #overlay>
                    <a-menu @click="onItemMenu($event, item)">
                      <a-menu-item key="rename">
                        <EditOutlined />
                        重命名
                      </a-menu-item>
                      <a-menu-item key="delete" danger>
                        <DeleteOutlined />
                        删除
                      </a-menu-item>
                    </a-menu>
                  </template>
                </a-dropdown>
              </div>
            </div>
          </template>
          <div v-else class="history-empty">
            <span v-if="chat.loadingConversations">正在加载…</span>
            <span v-else-if="keyword">没有匹配的对话</span>
            <span v-else>还没有对话，开始第一段吧</span>
          </div>
        </div>
      </div>

      <div v-if="selecting" class="batch-bar">
        <span class="batch-count">已选 {{ selectedIds.length }} 个</span>
        <div class="batch-actions">
          <button type="button" class="batch-btn" :disabled="!selectedIds.length" @click="selectedIds = []">
            清空
          </button>
          <button
            type="button"
            class="batch-btn danger"
            :disabled="!selectedIds.length || deletingBatch"
            @click="confirmBatchDelete"
          >
            <DeleteOutlined />
            删除
          </button>
        </div>
      </div>

      <div class="sidebar-foot">
        <UsageCard :usage="usage" />
        <a-dropdown placement="topRight" :trigger="['click']">
          <button type="button" class="user-card" aria-label="账号菜单">
            <span class="user-avatar">{{ user?.avatar_text ?? 'U' }}</span>
            <span class="user-meta">
              <span class="user-name">{{ user?.display_name || user?.nickname || user?.email || '未登录' }}</span>
              <span class="user-email" :title="user?.email">{{ user?.email }}</span>
            </span>
            <MoreOutlined class="user-more" />
          </button>
          <template #overlay>
            <a-menu @click="onUserMenu">
              <div class="user-menu-head">
                <span class="user-menu-name">{{ user?.nickname }}</span>
                <span class="user-menu-plan">{{ planLabel(user?.plan ?? 'free') }}</span>
              </div>
              <a-menu-divider />
              <a-menu-item v-if="installAvailable" key="install">
                <MobileOutlined />
                安装到桌面
              </a-menu-item>
              <a-menu-item key="account">
                <UserOutlined />
                账号与密码
              </a-menu-item>
              <a-menu-item key="personal-mcp">
                <ApiOutlined />
                MCP 管理
              </a-menu-item>
              <a-menu-item key="personal-skills">
                <FileZipOutlined />
                Skill 管理
              </a-menu-item>
              <a-menu-item key="tasks">
                <ClockCircleOutlined />
                定时任务管理
              </a-menu-item>
              <a-menu-item key="memory">
                <BulbOutlined />
                小橘对你的了解
              </a-menu-item>
              <a-menu-item key="store">
                <DatabaseOutlined />
                存储管理
              </a-menu-item>
              <a-menu-item key="logout">
                <LogoutOutlined />
                退出登录
              </a-menu-item>
            </a-menu>
          </template>
        </a-dropdown>
      </div>
    </template>

    <template v-else>
      <div class="collapsed-body">
        <a-tooltip title="新建对话" placement="right">
          <button type="button" class="rail-btn primary" aria-label="新建对话" @click="newChat">
            <PlusOutlined />
          </button>
        </a-tooltip>
        <a-tooltip title="搜索对话" placement="right">
          <button type="button" class="rail-btn" aria-label="搜索对话" @click="expandSearch">
            <SearchOutlined />
          </button>
        </a-tooltip>
        <div class="rail-divider" />
        <a-tooltip
          v-for="item in chat.conversations.slice(0, 7)"
          :key="item.id"
          :title="`${item.title} · ${conversationTime(item)}`"
          placement="right"
        >
          <button
            type="button"
            class="rail-conv"
            :class="{ active: currentId === item.id }"
            :aria-label="item.title"
            @click="openConversation(item)"
          >
            {{ titleInitial(item.title) }}
          </button>
        </a-tooltip>
      </div>
      <div class="collapsed-foot">
        <a-tooltip :title="user?.nickname" placement="right">
          <button type="button" class="rail-avatar" aria-label="账号设置" @click="accountOpen = true">
            {{ user?.avatar_text ?? 'U' }}
          </button>
        </a-tooltip>
      </div>
    </template>

    <AccountSettingsModal v-model:open="accountOpen" />

    <a-modal
      v-model:open="renameOpen"
      title="重命名对话"
      :confirm-loading="renaming"
      ok-text="保存"
      cancel-text="取消"
      @ok="submitRename"
    >
      <a-input v-model:value="renameTitle" :maxlength="60" placeholder="请输入对话标题" @press-enter="submitRename" />
    </a-modal>
  </aside>
</template>

<style scoped>
.chat-sidebar {
  display: flex;
  flex-direction: column;
  width: var(--dt-chat-sidebar);
  height: 100%;
  flex: 0 0 var(--dt-chat-sidebar);
  background: var(--dt-sidebar);
  border-right: 1px solid var(--dt-line);
  transition: width 0.18s ease, flex-basis 0.18s ease, transform 0.2s ease;
  z-index: 40;
}

.chat-sidebar.collapsed {
  width: var(--dt-chat-sidebar-collapsed);
  flex-basis: var(--dt-chat-sidebar-collapsed);
}

/* 悬停展开：脱离 flex 流浮在内容之上，避免把正文挤动 */
.chat-sidebar.hover-expanded {
  position: absolute;
  top: 0;
  left: 0;
  bottom: 0;
  width: var(--dt-chat-sidebar);
  flex-basis: var(--dt-chat-sidebar);
  box-shadow: 0 12px 32px rgb(0 0 0 / 18%);
  z-index: 60;
}

.sidebar-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  height: calc(64px + env(safe-area-inset-top));
  padding: env(safe-area-inset-top) calc(14px + env(safe-area-inset-right)) 0
    calc(18px + env(safe-area-inset-left));
  flex: 0 0 calc(64px + env(safe-area-inset-top));
}

.collapsed .sidebar-head {
  justify-content: center;
  padding: env(safe-area-inset-top) env(safe-area-inset-right) 0 env(safe-area-inset-left);
}

.brand-mini {
  display: inline-flex;
  padding: 0;
  border: none;
  background: transparent;
  cursor: pointer;
}

.collapse-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: var(--dt-text-muted);
  font-size: 15px;
  cursor: pointer;
}

.collapse-btn:hover {
  background: var(--dt-line-soft);
  color: var(--dt-text);
}

.sidebar-body {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  padding: 2px 12px 0;
}

.new-chat {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  height: 38px;
  padding: 0 11px;
  border: 1px solid var(--dt-line);
  border-radius: 10px;
  background: var(--dt-surface);
  color: var(--dt-text-secondary);
  font-size: 12.4px;
  font-weight: 600;
  cursor: pointer;
  transition: border-color 0.16s ease, color 0.16s ease, background 0.16s ease;
}

.new-chat:hover {
  border-color: var(--dt-brand);
  color: var(--dt-brand-hover);
  background: var(--dt-brand-softer);
}

.new-chat.locked {
  opacity: 0.6;
}

.new-label {
  flex: 1;
  text-align: left;
}

.new-chat kbd {
  border: none;
  background: transparent;
  color: var(--dt-text-disabled);
  font-family: var(--dt-mono);
  font-size: 9.4px;
  letter-spacing: 0.2px;
}

.search-input {
  margin: 10px 0 6px;
  height: 34px;
  border-radius: 9px;
  background: var(--dt-surface);
}

.search-input :deep(.ant-input-affix-wrapper) {
  border-color: #e7eaf0;
  background: var(--dt-surface);
  border-radius: 9px;
  padding-inline: 10px;
}

.search-input :deep(input) {
  font-size: 11.8px;
}

.search-icon {
  color: var(--dt-text-faint);
  font-size: 12px;
}

.history {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 4px 0 12px;
  margin-right: -4px;
  padding-right: 4px;
}

.history-group + .history-group {
  margin-top: 10px;
}

.group-label {
  padding: 8px 8px 5px;
  color: var(--dt-text-faint);
  font-size: 10.2px;
  font-weight: 650;
  letter-spacing: 0.5px;
}

.history-item {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 34px;
  padding: 0 7px 0 9px;
  border-radius: 8px;
  color: var(--dt-text-secondary);
  font-size: 12.4px;
  cursor: pointer;
  outline: none;
}

.history-item:hover {
  background: var(--dt-hover);
}

.history-item.active {
  background: var(--dt-brand-soft);
  color: var(--dt-brand-hover);
  font-weight: 600;
}

.history-item.locked {
  cursor: not-allowed;
}

.item-icon {
  flex: 0 0 auto;
  font-size: 12.6px;
  color: var(--dt-text-faint);
}

.history-item.active .item-icon {
  color: var(--dt-brand);
}

.item-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.more {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--dt-text-muted);
  opacity: 0;
  cursor: pointer;
}

.history-item:hover .more,
.history-item:focus-within .more,
.history-item.active .more {
  opacity: 1;
}

.more:hover {
  background: var(--dt-surface);
}

.history-empty {
  padding: 26px 10px;
  color: var(--dt-text-faint);
  font-size: 11.4px;
  text-align: center;
}

.sidebar-foot {
  flex: 0 0 auto;
  padding: 10px 12px calc(12px + env(safe-area-inset-bottom));
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.user-card {
  display: flex;
  align-items: center;
  gap: 9px;
  width: 100%;
  padding: 7px 8px;
  border: none;
  border-radius: 9px;
  background: transparent;
  text-align: left;
  cursor: pointer;
}

.user-card:hover {
  background: var(--dt-hover);
}

.user-avatar,
.rail-avatar {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border-radius: 50%;
  background: var(--dt-brand-soft);
  color: var(--dt-brand-hover);
  font-size: 12.6px;
  font-weight: 700;
  flex: 0 0 auto;
}

.user-meta {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
  flex: 1;
}

.user-name {
  color: var(--dt-text);
  font-size: 12.2px;
  font-weight: 620;
  line-height: 16px;
}

.user-email {
  color: var(--dt-text-faint);
  font-family: var(--dt-mono);
  font-size: 9.4px;
  line-height: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.user-more {
  color: var(--dt-text-faint);
  font-size: 13px;
}

.user-menu-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 8px 12px 6px;
}

.user-menu-name {
  color: var(--dt-text);
  font-size: 12.4px;
  font-weight: 650;
}

.user-menu-plan {
  color: var(--dt-text-faint);
  font-size: 10.4px;
}

.collapsed-body {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  flex: 1;
  min-height: 0;
  padding: 10px 0;
  overflow-y: auto;
  overscroll-behavior: contain;
}

.rail-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 38px;
  height: 38px;
  border: none;
  border-radius: 10px;
  background: transparent;
  color: var(--dt-text-muted);
  font-size: 15px;
  cursor: pointer;
}

.rail-btn:hover {
  background: var(--dt-line-soft);
  color: var(--dt-text);
}

.rail-btn.primary {
  background: var(--dt-surface);
  border: 1px solid #e3e7ef;
  color: var(--dt-brand);
  box-shadow: 0 1px 2px rgba(16, 24, 40, 0.04);
}

.rail-divider {
  width: 24px;
  height: 1px;
  margin: 4px 0;
  background: var(--dt-line);
}

.rail-conv {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border: none;
  border-radius: 9px;
  background: transparent;
  color: var(--dt-text-muted);
  font-size: 11.4px;
  font-weight: 600;
  cursor: pointer;
}

.rail-conv:hover {
  background: var(--dt-line-soft);
}

.rail-conv.active {
  background: var(--dt-brand-soft);
  color: var(--dt-brand-hover);
}

.collapsed-foot {
  display: flex;
  justify-content: center;
  padding: 10px 0 calc(12px + env(safe-area-inset-bottom));
  flex: 0 0 auto;
}

.rail-avatar {
  border: none;
  cursor: pointer;
}

@media (max-width: 768px) {
  /* 避免 iOS Safari 聚焦搜索框时放大整页 */
  .search-input :deep(input) {
    font-size: 16px;
  }
}

.chat-sidebar.mobile .sidebar-head {
  /* 抽屉本身已经有 padding-left 安全区，头部不再重复叠加 */
  padding-left: 18px;
  padding-right: 14px;
}

.chat-sidebar.mobile {
  position: fixed;
  inset: 0 auto 0 0;
  height: 100vh;
  height: 100svh;
  height: 100dvh;
  width: calc(280px + env(safe-area-inset-left));
  flex-basis: calc(280px + env(safe-area-inset-left));
  padding-left: env(safe-area-inset-left);
  transform: translateX(-100%);
  box-shadow: 0 18px 40px rgba(16, 24, 40, 0.18);
}

.chat-sidebar.mobile.mobile-open {
  transform: translateX(0);
}

/* 搜索行：输入框 + 管理按钮 */
.search-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.search-row .search-input {
  flex: 1 1 auto;
  min-width: 0;
}

.select-toggle {
  flex: 0 0 auto;
  height: 32px;
  padding: 0 10px;
  border: 1px solid var(--dt-line);
  border-radius: 8px;
  background: transparent;
  color: var(--dt-text-secondary);
  font-size: 12px;
  cursor: pointer;
  transition: color 0.15s ease, border-color 0.15s ease, background 0.15s ease;
}

.select-toggle:hover {
  color: var(--dt-text);
  border-color: var(--dt-brand);
}

.select-toggle.active {
  color: var(--dt-brand);
  border-color: var(--dt-brand);
  background: color-mix(in srgb, var(--dt-brand) 10%, transparent);
}

.group-label {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.group-select {
  border: none;
  background: transparent;
  color: var(--dt-brand);
  font-size: 11px;
  cursor: pointer;
  padding: 0;
}

.history-item.selecting {
  cursor: pointer;
}

.history-item.picked {
  background: color-mix(in srgb, var(--dt-brand) 12%, transparent);
}

.pick-box {
  flex: 0 0 auto;
  width: 16px;
  height: 16px;
  margin-right: 2px;
  border: 1.5px solid var(--dt-line);
  border-radius: 5px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: #fff;
  transition: background 0.15s ease, border-color 0.15s ease;
}

.pick-box.on {
  background: var(--dt-brand);
  border-color: var(--dt-brand);
}

/* 底部批量条 */
.batch-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin: 8px 12px 0;
  padding: 8px 10px;
  border: 1px solid var(--dt-line);
  border-radius: 10px;
  background: var(--dt-surface);
}

.batch-count {
  font-size: 12px;
  color: var(--dt-text-secondary);
}

.batch-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.batch-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 10px;
  border: 1px solid var(--dt-line);
  border-radius: 7px;
  background: transparent;
  color: var(--dt-text-secondary);
  font-size: 12px;
  cursor: pointer;
}

.batch-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.batch-btn.danger:not(:disabled) {
  color: #d92d20;
  border-color: color-mix(in srgb, #d92d20 40%, transparent);
}
</style>
