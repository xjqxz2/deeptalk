<script setup lang="ts">
/** 对话顶栏：标题、保存态、新建、模型选择、连接状态与账号菜单。 */
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Modal } from 'ant-design-vue'
import {
  BulbOutlined,
  ApiOutlined,
  AppstoreOutlined,
  ClockCircleOutlined,
  DatabaseOutlined,
  FileZipOutlined,
  LogoutOutlined,
  MenuOutlined,
  MobileOutlined,
  MoreOutlined,
  ShareAltOutlined,
  UserOutlined,
  WarningOutlined,
} from '@ant-design/icons-vue'
import { useAppStore } from '@/stores/app'
import { useChatStore } from '@/stores/chat'
import { usePwaInstall } from '@/composables/usePwaInstall'
import { useUserStore } from '@/stores/user'
import { useAppPanelStore } from '@/stores/appPanel'
import AccountSettingsModal from '@/components/business/AccountSettingsModal.vue'
import ShareModal from '@/components/business/ShareModal.vue'

const app = useAppStore()
const chat = useChatStore()
const userStore = useUserStore()
const appPanel = useAppPanelStore()
const router = useRouter()
const route = useRoute()
const { available: installAvailable, install: installApp } = usePwaInstall()

const accountOpen = ref(false)
const shortcutsOpen = ref(false)
const shareOpen = ref(false)

const title = computed(() => {
  if (route.name === 'chat-empty') return '新对话'
  // 个人 MCP 与 Skill 页没有会话，标题固定
  if (route.name === 'personal-mcp') return 'MCP 管理'
  if (route.name === 'personal-skills') return 'Skill 管理'
  // 定时任务管理页同样没有会话，标题固定
  if (route.name === 'tasks') return '定时任务管理'
  // 记忆页也没有会话，标题固定
  if (route.name === 'memory') return '小橘对你的了解'
  // 存储管理页也没有会话，标题固定
  if (route.name === 'store') return '存储管理'
  return chat.current?.title || '对话'
})

/** 空态或没有消息时不能分享。 */
const canShare = computed(() => Boolean(chat.current?.id) && chat.messages.length > 0)

const initial = computed(() => userStore.user?.avatar_text ?? 'U')

/** 新建对话；生成中禁止切换。 */
async function newChat(): Promise<void> {
  chat.startNewDraft()
  await router.push({ name: 'chat-empty' })
}

/** 头像菜单。 */
function onUserMenu(info: { key: string }): void {
  if (info.key === 'install') void installApp()
  if (info.key === 'account') accountOpen.value = true
  if (info.key === 'personal-mcp') void openPage('personal-mcp')
  if (info.key === 'personal-skills') void openPage('personal-skills')
  if (info.key === 'tasks') void openPage('tasks')
  if (info.key === 'memory') void openPage('memory')
  if (info.key === 'store') void openPage('store')
  if (info.key === 'apps') appPanel.toggle()
  if (info.key === 'logout') void logout()
}

/** 打开 MCP 管理、Skill 管理、定时任务管理或存储管理页。 */
async function openPage(name: 'personal-mcp' | 'personal-skills' | 'tasks' | 'store' | 'memory'): Promise<void> {
  await router.push({ name })
}

/** 更多菜单。 */
function onMoreMenu(info: { key: string }): void {
  if (info.key === 'share') void openShare()
  if (info.key === 'install') void installApp()
  if (info.key === 'shortcuts') shortcutsOpen.value = true
  if (info.key === 'new') void newChat()
  if (info.key === 'apps') appPanel.toggle()
  if (info.key === 'account') accountOpen.value = true
  if (info.key === 'logout') void logout()
}

/** 打开分享弹窗；空会话没有可分享的内容。 */
async function openShare(): Promise<void> {
  if (!canShare.value) return
  shareOpen.value = true
}

/** 退出登录：顶栏入口同样要二次确认，避免误触掉线。 */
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
  await router.push({ name: 'login' })
}
</script>

<template>
  <header class="chat-topbar">
    <div class="topbar-left">
      <button
        v-if="app.sidebarCollapsed || app.isMobile"
        type="button"
        class="menu-btn"
        aria-label="展开侧栏"
        @click="app.toggleSidebar"
      >
        <MenuOutlined />
      </button>
      <h1 class="title" :title="title">{{ title }}</h1>
    </div>

    <div class="topbar-right">
      <a-dropdown :trigger="['click']" placement="bottomRight">
        <button type="button" class="avatar" aria-label="账号菜单">{{ initial }}</button>
        <template #overlay>
          <a-menu @click="onUserMenu">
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
            <a-menu-item key="apps">
              <AppstoreOutlined />
              应用面板
            </a-menu-item>
            <a-menu-item key="logout">
              <LogoutOutlined />
              退出登录
            </a-menu-item>
          </a-menu>
        </template>
      </a-dropdown>
      <a-tooltip title="应用面板" placement="bottom">
        <button
          type="button"
          class="more-btn"
          :class="{ active: appPanel.open }"
          aria-label="打开应用面板"
          @click="appPanel.toggle()"
        >
          <AppstoreOutlined />
        </button>
      </a-tooltip>
      <a-tooltip title="分享对话" placement="bottom">
        <button
          type="button"
          class="more-btn"
          aria-label="分享对话"
          :disabled="!canShare"
          @click="openShare"
        >
          <ShareAltOutlined />
        </button>
      </a-tooltip>
      <a-dropdown :trigger="['click']" placement="bottomRight">
        <button type="button" class="more-btn" aria-label="更多操作">
          <MoreOutlined />
        </button>
        <template #overlay>
          <a-menu @click="onMoreMenu">
            <a-menu-item v-if="installAvailable" key="install">
              <MobileOutlined />
              安装到桌面
            </a-menu-item>
            <a-menu-item key="share" :disabled="!canShare">
              <ShareAltOutlined />
              分享对话
            </a-menu-item>
            <a-menu-item key="shortcuts">键盘快捷键</a-menu-item>
            <a-menu-item key="apps">
              <AppstoreOutlined />
              应用面板
            </a-menu-item>
            <a-menu-item key="new">新建对话</a-menu-item>
            <a-menu-divider />
            <a-menu-item key="logout" danger>
              <LogoutOutlined />
              退出登录
            </a-menu-item>
          </a-menu>
        </template>
      </a-dropdown>
    </div>

    <AccountSettingsModal v-model:open="accountOpen" />
    <ShareModal v-model:open="shareOpen" :conversation-id="chat.current?.id ?? null" :title="title" />

    <a-modal v-model:open="shortcutsOpen" title="键盘快捷键" :footer="null" :width="420">
      <div class="shortcuts">
        <div class="shortcut-row"><span>发送消息</span><kbd>Enter</kbd></div>
        <div class="shortcut-row"><span>换行</span><kbd>Shift + Enter</kbd></div>
        <div class="shortcut-row"><span>停止生成</span><kbd>Esc</kbd></div>
        <div class="shortcut-row"><span>新建对话</span><kbd>Ctrl / ⌘ + K</kbd></div>
        <div class="shortcut-row"><span>关闭侧栏</span><kbd>Ctrl / ⌘ + B</kbd></div>
        <p class="shortcut-hint">
          <WarningOutlined />
          生成中切换会话会先停止当前生成，已输出内容会保留。
        </p>
      </div>
    </a-modal>
  </header>
</template>

<style scoped>
.chat-topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  height: calc(var(--dt-chat-topbar) + env(safe-area-inset-top));
  flex: 0 0 calc(var(--dt-chat-topbar) + env(safe-area-inset-top));
  padding: env(safe-area-inset-top) calc(18px + env(safe-area-inset-right)) 0
    calc(20px + env(safe-area-inset-left));
  border-bottom: 1px solid var(--dt-line);
  background: var(--dt-surface);
}

.topbar-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.menu-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: var(--dt-text-muted);
  font-size: 15px;
  cursor: pointer;
}

.menu-btn:hover {
  background: var(--dt-hover);
}

.title {
  margin: 0;
  color: var(--dt-text);
  font-size: 13.6px;
  font-weight: 650;
  letter-spacing: -0.1px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 360px;
}

.topbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 0 0 auto;
}

.avatar {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border: none;
  border-radius: 50%;
  background: var(--dt-brand-soft);
  color: var(--dt-brand-hover);
  font-size: 12.6px;
  font-weight: 700;
  cursor: pointer;
}

.more-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 30px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: var(--dt-text-muted);
  font-size: 15px;
  cursor: pointer;
}

.more-btn:hover:not(:disabled) {
  background: var(--dt-hover);
}

.more-btn:disabled {
  color: var(--dt-text-disabled);
  cursor: not-allowed;
}

/* 面板打开时按钮保持高亮，让用户知道右侧那条是应用面板 */
.more-btn.active {
  color: var(--dt-brand);
  background: var(--dt-brand-soft);
}

.shortcuts {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.shortcut-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 9px 2px;
  border-bottom: 1px solid var(--dt-line-soft);
  color: var(--dt-text-secondary);
  font-size: 12.4px;
}

.shortcut-row kbd {
  padding: 2px 7px;
  border: 1px solid var(--dt-line);
  border-radius: 6px;
  background: var(--dt-bg);
  color: var(--dt-text-muted);
  font-family: var(--dt-mono);
  font-size: 10.4px;
}

.shortcut-hint {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin: 12px 0 0;
  color: var(--dt-text-faint);
  font-size: 11px;
  line-height: 17px;
}

@media (max-width: 900px) {
  .title {
    max-width: 180px;
  }
}

@media (max-width: 640px) {
  .chat-topbar {
    /* 保留刘海/灵动岛安全区（index.html 是 viewport-fit=cover，之前被 0 12px 覆盖会导致顶栏顶进状态栏） */
    padding: env(safe-area-inset-top) calc(12px + env(safe-area-inset-right)) 0
      calc(12px + env(safe-area-inset-left));
    border-bottom-color: var(--dt-line-soft);
  }

  .title {
    max-width: 210px;
    font-size: 15px;
    font-weight: 660;
  }

  .more-btn {
    display: none;
  }
}
</style>
