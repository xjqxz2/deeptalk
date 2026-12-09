<script setup lang="ts">
/**
 * 对话主壳：侧栏 + 顶栏 + 内容区。
 * 负责一次性加载模型与会话、响应式断点、以及全局快捷键（Ctrl/⌘+K、Esc、Ctrl/⌘+B）。
 */
import { onBeforeUnmount, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { message } from 'ant-design-vue'
import { useAppStore } from '@/stores/app'
import { useChatStore } from '@/stores/chat'
import { useAppPanelStore } from '@/stores/appPanel'
import { usePwaInstall } from '@/composables/usePwaInstall'
import ChatSidebar from '@/components/layout/ChatSidebar.vue'
import ChatTopbar from '@/components/layout/ChatTopbar.vue'
import AppPanel from '@/components/business/AppPanel.vue'
import PwaInstallGuide from '@/components/business/PwaInstallGuide.vue'

const app = useAppStore()
const chat = useChatStore()
const appPanel = useAppPanelStore()
const router = useRouter()
const { ios, android, iosSafari, guideOpen } = usePwaInstall()

/** 窗口宽度变化时同步断点。 */
function onResize(): void {
  app.syncViewport(window.innerWidth)
}

/** 全局快捷键：新建、停止、折叠侧栏。 */
function onKeydown(event: KeyboardEvent): void {
  const meta = event.metaKey || event.ctrlKey
  if (meta && event.key.toLowerCase() === 'k') {
    event.preventDefault()
    void newChat()
    return
  }
  if (meta && event.key.toLowerCase() === 'b') {
    event.preventDefault()
    app.toggleSidebar()
    return
  }
  if (event.key === 'Escape' && chat.generating) {
    event.preventDefault()
    chat.stop()
    message.info('已停止生成')
  }
}

/** 新建对话；原会话的生成会在后台继续。 */
async function newChat(): Promise<void> {
  chat.startNewDraft()
  app.closeMobileSidebar()
  await router.push({ name: 'chat-empty' })
}

onMounted(async () => {
  app.syncViewport(window.innerWidth)
  window.addEventListener('resize', onResize)
  window.addEventListener('keydown', onKeydown)
  try {
    await Promise.all([chat.loadModels(), chat.loadConversations()])
  } catch {
    message.error('初始化失败，请确认后端服务已启动')
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', onResize)
  window.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <div class="chat-shell">
    <ChatSidebar />
    <button
      v-if="app.isMobile && app.mobileSidebarOpen"
      type="button"
      class="sidebar-backdrop"
      aria-label="关闭侧栏"
      @click="app.closeMobileSidebar"
    />
    <div class="chat-main">
      <ChatTopbar />
      <main class="chat-content">
        <router-view />
      </main>
    </div>
    <!-- 右侧应用面板：只在打开时挂载，否则会白占一栏宽度；
         桌面端是第三栏，窄屏与移动端由组件内部样式变成浮层 -->
    <AppPanel v-if="appPanel.open" />

    <PwaInstallGuide v-model:open="guideOpen" :ios="ios" :android="android" :ios-safari="iosSafari" />
  </div>
</template>

<style scoped>
.chat-shell {
  /* 悬停展开的侧栏以绝对定位浮在内容之上，需要这里作为定位上下文 */
  position: relative;
  display: flex;
  height: 100vh;
  height: 100svh;
  height: 100dvh;
  overflow: hidden;
  background: var(--dt-surface);
}

.chat-main {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-width: 0;
  background: var(--dt-surface);
}

.chat-content {
  position: relative;
  flex: 1;
  min-height: 0;
  overflow: hidden;
}

.sidebar-backdrop {
  position: fixed;
  inset: 0;
  z-index: 35;
  border: none;
  background: rgba(16, 24, 40, 0.32);
  backdrop-filter: blur(1px);
  cursor: pointer;
}
</style>
