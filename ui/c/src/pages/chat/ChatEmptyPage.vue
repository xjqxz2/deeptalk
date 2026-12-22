<script setup lang="ts">
/**
 * 空态工作台：品牌问候 + 输入区。
 * 首条消息发送时创建会话，再跳到会话页由同一条 SSE 流继续渲染。
 */
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { message } from 'ant-design-vue'
import { BrandMark } from '@deeptalk/shared'
import { useChatStore } from '@/stores/chat'
import { useAppStore } from '@/stores/app'
import Composer from '@/components/business/Composer.vue'
import { useFileDrop } from '@/composables/useFileDrop'
import { PaperClipOutlined } from '@ant-design/icons-vue'

const app = useAppStore()
const chat = useChatStore()
const router = useRouter()

/** 输入内容。 */
const prompt = ref('')

/** 选择/粘贴图片后上传；失败时保留已上传的图片并提示。 */
async function handleAddFiles(files: File[]): Promise<void> {
  try {
    await chat.uploadFiles(files)
  } catch (error) {
    message.error(error instanceof Error ? error.message : '图片上传失败')
  }
}

/** 首页也能拖文件：用户最常见的动作就是先把文件拖进来再问。 */
const { dragging, handlers: dropHandlers } = useFileDrop(handleAddFiles)

/** 发送首条消息：先创建会话，再跳转并把内容交给会话页发送。 */
async function handleSend(): Promise<void> {
  const text = prompt.value.trim()
  if (!text && chat.attachments.length === 0) return
  if (!chat.models.length) {
    message.warning('当前没有可用模型，请联系管理员')
    return
  }
  if (chat.generating) return
  try {
    const conversation = await chat.createConversation()
    chat.queuePrompt(text)
    prompt.value = ''
    await router.push({ name: 'chat-session', params: { id: conversation.public_id || conversation.id } })
  } catch (error) {
    message.error(error instanceof Error ? error.message : '创建对话失败，请稍后重试')
  }
}

onMounted(() => {
  // 回到空态时清掉上一条草稿，避免顶部标题与内容错位
  chat.startNewDraft()
})
</script>

<template>
  <div
    class="chat-empty"
    @dragenter="dropHandlers.dragenter"
    @dragover="dropHandlers.dragover"
    @dragleave="dropHandlers.dragleave"
    @drop="dropHandlers.drop"
  >
    <!-- 品牌问候占满输入区以上的剩余高度并上下居中（手机端对齐 DeepSeek 手机网页） -->
    <div class="empty-main">
      <div class="empty-hero dt-fade-up">
        <div class="hero-mark">
          <BrandMark :size="56" :radius="17" />
        </div>
        <h1>我是 小橘，很高兴见到你！</h1>
        <p class="empty-sub">随时提问，也可以把图片、文档交给小橘读</p>
      </div>
    </div>

    <!-- 输入区固定在底部（手机端像 DeepSeek 手机网页那样贴底，带安全区留白） -->
    <div class="empty-dock">
      <div class="empty-composer">
        <Composer
          v-model:text="prompt"
          :attachments="chat.attachments"
          :uploading="chat.uploading"
          :generating="chat.generating"
          :autofocus="!app.isMobile"
          @add-files="handleAddFiles"
          @remove-attachment="chat.removeAttachment"
          @send="handleSend"
        />
      </div>
    </div>

    <div v-if="dragging" class="drop-overlay" aria-hidden="true">
      <div class="drop-card">
        <PaperClipOutlined />
        <p class="drop-title">松手就能让小橘读</p>
        <p class="drop-desc">支持图片、Markdown、文本、PDF 等文件</p>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* 与会话页一致的拖拽遮罩 */
.drop-overlay {
  position: absolute;
  inset: 0;
  z-index: 30;
  display: grid;
  place-items: center;
  background: color-mix(in srgb, var(--dt-bg) 78%, transparent);
  backdrop-filter: blur(2px);
  pointer-events: none;
}

.drop-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 28px 36px;
  border: 2px dashed var(--dt-brand);
  border-radius: var(--dt-radius-card);
  background: var(--dt-surface);
  color: var(--dt-brand);
  font-size: 26px;
  box-shadow: var(--dt-shadow-pop);
}

.drop-title {
  margin: 0;
  color: var(--dt-text);
  font-size: 15px;
  font-weight: 600;
}

.drop-desc {
  margin: 0;
  color: var(--dt-text-muted);
  font-size: 12.5px;
}

.chat-empty {
  position: relative;
  display: flex;
  flex-direction: column;
  height: 100%;
  overflow: hidden;
}

.empty-main {
  display: flex;
  flex: 1 1 auto;
  align-items: center;
  justify-content: center;
  min-height: 0;
  width: 100%;
  padding: 32px 24px 12px;
  overflow-y: auto;
  overscroll-behavior: contain;
  -webkit-overflow-scrolling: touch;
}

.empty-hero {
  display: flex;
  flex-direction: column;
  align-items: center;
  width: 100%;
  max-width: var(--dt-chat-max, 752px);
}

.hero-mark {
  display: inline-flex;
  margin-bottom: 20px;
}

.empty-hero h1 {
  margin: 0;
  color: var(--dt-text);
  font-size: 30px;
  line-height: 1.35;
  font-weight: 730;
  letter-spacing: -0.5px;
  text-align: center;
}

.empty-sub {
  margin: 10px 0 0;
  color: var(--dt-text-faint);
  font-size: 12.6px;
  line-height: 1.6;
  text-align: center;
}

.empty-dock {
  flex: 0 0 auto;
  width: 100%;
  padding: 16px 24px calc(28px + env(safe-area-inset-bottom));
  background: linear-gradient(180deg, rgba(255, 255, 255, 0) 0%, var(--dt-surface) 22%);
}

.empty-composer {
  width: 100%;
  max-width: var(--dt-composer-max, 752px);
  margin: 0 auto;
}

@media (max-width: 768px) {
  .empty-main {
    padding: 20px calc(20px + env(safe-area-inset-right)) 16px calc(20px + env(safe-area-inset-left));
  }

  .empty-hero h1 {
    font-size: 24px;
  }

  .empty-sub {
    margin-top: 8px;
    font-size: 12px;
  }

  .hero-mark {
    margin-bottom: 16px;
  }

  .empty-dock {
    padding: 8px calc(12px + env(safe-area-inset-right)) calc(6px + env(safe-area-inset-bottom))
      calc(12px + env(safe-area-inset-left));
  }
}
</style>
