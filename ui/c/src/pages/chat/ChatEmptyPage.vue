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
    <div class="empty-scroll">
      <div class="empty-hero dt-fade-up">
        <div class="hero-mark">
          <BrandMark :size="52" :radius="15" />
        </div>
        <h1>我是 小橘，很高兴见到你！</h1>
      </div>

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
  height: 100%;
  overflow-y: auto;
}

.empty-scroll {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 42px;
  min-height: 100%;
  padding: 48px 40px calc(112px + env(safe-area-inset-bottom));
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
  margin-bottom: 24px;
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

.empty-composer {
  width: 100%;
  max-width: var(--dt-composer-max, 752px);
}

@media (max-width: 900px) {
  .empty-scroll {
    justify-content: flex-start;
    padding: 40px 24px calc(24px + env(safe-area-inset-bottom));
    gap: 30px;
  }
}

@media (max-width: 600px) {
  .empty-scroll {
    padding: 28px 16px calc(16px + env(safe-area-inset-bottom));
  }

  .empty-hero h1 {
    font-size: 24px;
  }
}
</style>
