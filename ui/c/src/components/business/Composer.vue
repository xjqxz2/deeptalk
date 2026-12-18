<script setup lang="ts">
/**
 * 输入区：1–8 行自适应，Enter 发送 / Shift+Enter 换行。
 * 生成中切换为“停止生成”，并保留用户已输入的内容。
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { Attachment } from '@deeptalk/shared'
import { message } from 'ant-design-vue'
import ModelSelect from './ModelSelect.vue'
import { fetchMemoryState, setMemoryInject } from '@/services/memory'
import {
  ArrowUpOutlined,
  BulbOutlined,
  CloseOutlined,
  FileTextOutlined,
  LoadingOutlined,
  PaperClipOutlined,
} from '@ant-design/icons-vue'

const props = withDefaults(
  defineProps<{
    text: string
    attachments?: Attachment[]
    uploading?: boolean
    generating: boolean
    disabled?: boolean
    placeholder?: string
    autofocus?: boolean
  }>(),
  {
    disabled: false,
    attachments: () => [],
    uploading: false,
    placeholder: '给 小橘 发送消息…',
    autofocus: false,
  },
)

const emit = defineEmits<{
  (event: 'update:text', value: string): void
  (event: 'add-files', files: File[]): void
  (event: 'remove-attachment', id: number): void
  (event: 'send'): void
  (event: 'stop'): void
}>()

/** textarea 引用，用于自适应高度与聚焦。 */
const textarea = ref<HTMLTextAreaElement | null>(null)
/** 文件选择框引用。 */
const fileInput = ref<HTMLInputElement | null>(null)
/**
 * 本地草稿：textarea 用原生 v-model 绑定，由 Vue 负责输入法组合态（组词期间不更新绑定值）。
 * 之前是 `:value="text"` + 每次 input 都 emit：iOS Safari 在组词过程中收到父组件重渲染/回灌
 * 会打断输入法（候选消失、拼音上不了屏），粘贴后尤其容易触发。
 */
const draft = ref(props.text)
/** 中文输入法组合态：组词中不发送、不改高度、不覆盖草稿。 */
const composing = ref(false)

const canSend = computed(
  () =>
    (props.text.trim().length > 0 || (props.attachments?.length ?? 0) > 0) &&
    !props.uploading &&
    !props.disabled,
)

/** 生成中按发送是"插话"，会等这一轮结束再处理。 */
const sendLabel = computed(() => (props.generating ? '插话' : '发送消息'))

/** 自适应高度：最小一行，最多 8 行（约 192px）。 */
function resize(): void {
  const element = textarea.value
  if (!element) return
  // 组词期间不动布局：iOS Safari 在候选阶段改输入框高度会打断候选上屏。
  if (composing.value) return
  // 移动端首帧可能宽度为 0；此时按宽度 0 计算 scrollHeight 会把占位文案折成多行，
  // 留下一个异常高的输入框。先给最小高度，等真实布局完成后再计算。
  if (element.clientWidth === 0) {
    element.style.height = '52px'
    return
  }
  element.style.height = 'auto'
  element.style.height = `${Math.min(element.scrollHeight, 192)}px`
}

/** 把输入框聚焦到末尾。 */
function focus(): void {
  nextTick(() => {
    textarea.value?.focus()
    const length = draft.value.length
    textarea.value?.setSelectionRange(length, length)
  })
}

/** 打开系统文件选择框。 */
function pickFiles(): void {
  fileInput.value?.click()
}

/** 文件选择后交给页面/Store 上传，并清空 input 以便重复选择同一文件。 */
function onFileChange(event: Event): void {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files ?? [])
  input.value = ''
  if (files.length) emit('add-files', files)
}

/** 是否 iOS/iPadOS（iPadOS 13+ 的 UA 伪装成 Mac，用触点数区分）。 */
function isIOS(): boolean {
  if (/iP(ad|hone|od)/.test(navigator.userAgent)) return true
  return navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1
}

/**
 * 是否 iOS 27 及以上的 Safari（UA 里 `Version/27.x`）。
 * iOS 27 键盘上方的「从…粘贴」候选会把输入法组词卡死（粘贴后只能打出原始英文字母），
 * 下面的页面层粘贴接管只在这个系统版本上启用，避免影响其它 iOS 版本的原生粘贴。
 */
function isIOS27OrLater(): boolean {
  if (!isIOS()) return false
  const matched = /Version\/(\d+)/.exec(navigator.userAgent)
  return !!matched && Number(matched[1]) >= 27
}

/** 最近一次在 paste 事件里接管文本粘贴的时间戳（毫秒），用于避免 beforeinput 再插一遍。 */
let pasteHandledAt = 0

/** 剪贴板换行统一成 textarea 使用的 `\n`，否则长度校验会把 `\r\n` 误判成插入失败。 */
function normalizePastedText(text: string): string {
  return text.replace(/\r\n?/g, '\n')
}

/**
 * 用普通编辑命令把纯文本插入选区（iOS 27 粘贴绕行实验）。
 *
 * 系统粘贴走的是 WebKit/UIKit 的粘贴路径，iOS 27 键盘上方的「从…粘贴」候选正是从这里
 * 把输入法状态弄坏的。这里改成页面自己插入：优先 `execCommand('insertText')`（与正常
 * 打字走同一条编辑路径，会自己派发 input 让 v-model 同步）；失败或长度不符时直接替换
 * 选区并手动派发 input 兜底。插入后光标落在新文本末尾。
 */
function insertPlainText(element: HTMLTextAreaElement, text: string, start: number, end: number): void {
  const original = element.value
  const expectedLength = original.length - (end - start) + text.length
  element.focus()
  try {
    element.setSelectionRange(start, end)
  } catch {
    // 个别状态下选区不可设：仍按 start/end 计算替换结果
  }
  let inserted = false
  try {
    inserted = document.execCommand('insertText', false, text)
  } catch {
    inserted = false
  }
  if (!inserted || element.value.length !== expectedLength) {
    // 兜底：基于粘贴前的原文按选区拼接，再派发 input 让 v-model 把值同步回父组件
    element.value = original.slice(0, start) + text + original.slice(end)
    element.dispatchEvent(new Event('input', { bubbles: true }))
  }
  const caret = start + text.length
  try {
    element.setSelectionRange(caret, caret)
  } catch {
    // 忽略选区设置失败；聚焦和文本插入已完成
  }
}

/**
 * iOS Safari 的粘贴焦点修复。
 *
 * iOS 在粘贴时焦点状态不稳定：粘贴后输入框可能悄悄失焦（选区也丢了），之后键盘看着还在、
 * 却打不出字（中文输入法尤其明显），严重时整页按钮都点不动。只在「粘贴前已聚焦、粘贴后
 * 却失焦」时把焦点和光标放回粘贴后的末尾；仍聚焦时什么都不做，避免无谓打断键盘。
 */
function restoreFocusAfterPaste(element: HTMLTextAreaElement): void {
  if (!isIOS()) return
  if (document.activeElement !== element) return
  const start = element.selectionStart
  const end = element.selectionEnd
  const beforeLength = element.value.length
  window.setTimeout(() => {
    if (document.activeElement === element) return
    // 粘贴可能替换了选区：新光标 = 替换起点 + 实际插入长度
    const inserted = Math.max(0, element.value.length - beforeLength + (end - start))
    const caret = start + inserted
    element.focus()
    try {
      element.setSelectionRange(caret, caret)
    } catch {
      // 个别状态下 setSelectionRange 会抛错；聚焦成功已能恢复输入
    }
  }, 0)
}

/**
 * 粘贴：图片改成上传附件；iOS 27 的文本粘贴改走页面自己插入（见 insertPlainText），
 * 用来绕开系统「从…粘贴」候选触发输入法卡死的 bug；其余情况走浏览器默认粘贴。
 */
function onPaste(event: ClipboardEvent): void {
  const files = Array.from(event.clipboardData?.files ?? []).filter((file) => file.type.startsWith('image/'))
  if (files.length) {
    event.preventDefault()
    emit('add-files', files)
    return
  }
  const element = event.currentTarget as HTMLTextAreaElement | null
  // 组词中不接管：让系统先结束当前组词（正常打字时不会在这里粘贴）
  if (element && isIOS27OrLater() && !composing.value) {
    const text = normalizePastedText(event.clipboardData?.getData('text/plain') ?? '')
    if (text) {
      event.preventDefault()
      pasteHandledAt = Date.now()
      insertPlainText(element, text, element.selectionStart, element.selectionEnd)
      return
    }
  }
  if (element) restoreFocusAfterPaste(element)
}

/**
 * 兜底拦截粘贴：有的 iOS 粘贴路径不走 DOM paste 事件，而是直接派发
 * `beforeinput(inputType=insertFromPaste)`。能拿到文本就同样改成页面自己插入；
 * 拿不到文本（或刚刚已经在 paste 事件里处理过）就放行默认行为。
 */
function onBeforeInput(event: InputEvent): void {
  if (!isIOS27OrLater() || composing.value) return
  if (event.inputType !== 'insertFromPaste') return
  if (Date.now() - pasteHandledAt < 300) return
  const element = event.currentTarget as HTMLTextAreaElement | null
  if (!element) return
  const raw = event.data ?? event.dataTransfer?.getData('text/plain') ?? ''
  const text = normalizePastedText(raw)
  if (!text) return
  event.preventDefault()
  pasteHandledAt = Date.now()
  insertPlainText(element, text, element.selectionStart, element.selectionEnd)
}

/** 开始用输入法组词。 */
function onCompositionStart(): void {
  composing.value = true
}

/**
 * 组词结束：把最终上屏的文字同步给父组件，再重算高度。
 * 正常情况下 v-model 会在 compositionend 补发 input 更新 draft，这里再兜一次底，
 * 兼容不同 Safari 版本的事件顺序。
 */
function onCompositionEnd(): void {
  composing.value = false
  const value = textarea.value?.value ?? ''
  if (value !== draft.value) draft.value = value
  if (value !== props.text) emit('update:text', value)
  nextTick(resize)
}

/** 失焦时复位组词标志：组词中途失焦时浏览器可能不发 compositionend。 */
function onBlur(): void {
  composing.value = false
  // v-model 依赖元素上的 composing 标志；若它停在 true，之后的输入会被全部忽略。
  const element = textarea.value as (HTMLTextAreaElement & { composing?: boolean }) | null
  if (element?.composing) element.composing = false
}

/** 键盘规则：Enter 发送、Shift+Enter 换行、输入法组词中的回车不发送。 */
function onKeydown(event: KeyboardEvent): void {
  if (event.key !== 'Enter') return
  if (event.shiftKey) return
  // Safari 会在 compositionend 之后才派发「确认候选」的 keydown（此时 isComposing 已是
  // false），只认 isComposing 会把确认候选的回车拦成发送/换行，所以还要看 keyCode 229。
  if (composing.value || event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  if (!canSend.value) return
  emit('send')
}

/** 点击发送前再次校验空内容。 */
function submit(): void {
  if (!canSend.value) return
  emit('send')
}

// 父组件改 text（发送后清空、发送失败恢复、待发送回填）时同步到本地草稿；
// 组词过程中不覆盖，避免打断输入法。
watch(
  () => props.text,
  (value) => {
    if (composing.value) return
    if (value !== draft.value) draft.value = value
    nextTick(resize)
  },
)

// 本地草稿变化回写父组件；同步监听保证按 Enter 时父组件的 prompt 已是最新值。
watch(
  draft,
  (value) => {
    if (composing.value) return
    if (value !== props.text) emit('update:text', value)
    nextTick(resize)
  },
  { flush: 'sync' },
)

function onViewportResize(): void {
  resize()
}

onMounted(() => {
  // 等浏览器完成首帧布局后再量高度；iOS Safari 首帧宽度经常是 0
  requestAnimationFrame(() => {
    resize()
    if (props.autofocus) focus()
  })
  window.addEventListener('resize', onViewportResize)
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', onViewportResize)
})

/**
 * 记忆开关：控制这轮对话是否注入「小橘对你的了解」。
 * 状态存在服务端，换设备、重装都保持一致（见 /c/memory 的 inject 字段）。
 */
const memoryOn = ref(false)
const memoryBusy = ref(false)

/** 首次渲染时读一次开关状态。 */
onMounted(() => {
  void loadMemoryState()
})

async function loadMemoryState(): Promise<void> {
  try {
    const data = await fetchMemoryState()
    memoryOn.value = data.inject
  } catch {
    // 拿不到就按关闭处理：宁可少带记忆，也不要在用户没同意时注入
    memoryOn.value = false
  }
}

/** 切换并持久化。乐观更新：先改界面，失败再回滚。 */
async function toggleMemory(): Promise<void> {
  const next = !memoryOn.value
  memoryBusy.value = true
  memoryOn.value = next
  try {
    const data = await setMemoryInject(next)
    memoryOn.value = data.inject
  } catch {
    memoryOn.value = !next
    message.error('保存失败，请重试')
  } finally {
    memoryBusy.value = false
  }
}

defineExpose({ focus })
</script>

<template>
  <div class="composer" :class="{ generating }">
    <div class="composer-box">
      <div v-if="(attachments?.length ?? 0) > 0 || uploading" class="attachment-strip">
        <div
          v-for="item in attachments"
          :key="item.id"
          class="attachment-item"
          :class="{ 'is-doc': item.kind === 'document' }"
        >
          <img v-if="item.kind !== 'document'" :src="item.url" :alt="item.name" />
          <div v-else class="attachment-doc" :title="item.name">
            <FileTextOutlined />
            <span class="attachment-doc-name">{{ item.name }}</span>
            <span class="attachment-doc-meta">
              {{ (item.chars ?? 0) > 0 ? `已读取 ${item.chars} 字` : '未能读取正文' }}
            </span>
          </div>
          <button
            type="button"
            class="attachment-remove"
            :aria-label="`移除附件 ${item.name}`"
            @click="emit('remove-attachment', item.id)"
          >
            <CloseOutlined />
          </button>
        </div>
        <div v-if="uploading" class="attachment-uploading">
          <LoadingOutlined spin />
          <span>上传中</span>
        </div>
      </div>
      <input
        ref="fileInput"
        class="file-input"
        type="file"
        accept="image/*,.md,.markdown,.txt,.pdf,.json,.csv,.yaml,.yml,.log,.xml,.html,.go,.py,.js,.ts,.sql"
        multiple
        @change="onFileChange"
      />
      <textarea
        ref="textarea"
        v-model="draft"
        class="composer-input"
        rows="1"
        :placeholder="placeholder"
        :disabled="disabled"
        aria-label="消息输入框"
        @keydown="onKeydown"
        @paste="onPaste"
        @beforeinput="onBeforeInput"
        @compositionstart="onCompositionStart"
        @compositionend="onCompositionEnd"
        @blur="onBlur"
      />
      <div class="composer-toolbar">
        <div class="toolbar-left">
          <button
            class="icon-btn"
            type="button"
            :disabled="disabled || uploading"
            title="上传图片，或直接粘贴图片"
            aria-label="上传图片"
            @click="pickFiles"
          >
            <PaperClipOutlined />
          </button>
          <!-- 记忆开关：打开则这轮对话会带上「小橘对你的了解」，关闭则不带 -->
          <button
            class="icon-btn memory-btn"
            :class="{ on: memoryOn }"
            type="button"
            :disabled="memoryBusy"
            :title="memoryOn ? '记忆已开启：回答会参考小橘对你的了解' : '记忆已关闭：这轮回答不使用记忆'"
            :aria-label="memoryOn ? '关闭记忆' : '开启记忆'"
            :aria-pressed="memoryOn"
            @click="toggleMemory"
          >
            <BulbOutlined />
          </button>
        </div>
        <div class="toolbar-right">
          <ModelSelect />
          <button v-if="generating" type="button" class="stop-btn" @click="emit('stop')">
            <span class="stop-square" aria-hidden="true" />
            停止生成
          </button>
          <button
            type="button"
            class="send-btn"
            :class="{ 'send-btn-interject': generating }"
            :disabled="!canSend && !generating"
            :aria-label="sendLabel"
            @click="submit"
          >
            <ArrowUpOutlined />
          </button>
        </div>
      </div>
    </div>
    <p class="disclaimer">内容由 AI 生成，请仔细甄别</p>
  </div>
</template>

<style scoped>
/* 文档附件：没有缩略图，用文件名 + 读取状态表达 */
.attachment-item.is-doc {
  width: auto;
  min-width: 120px;
  max-width: 200px;
  height: auto;
  padding: 6px 8px;
  border: 1px solid var(--dt-line);
  border-radius: 10px;
  background: var(--dt-surface);
}

.attachment-doc {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  color: var(--dt-text);
}

.attachment-doc-name {
  overflow: hidden;
  font-size: 12.5px;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.attachment-doc-meta {
  flex: 0 0 auto;
  color: var(--dt-text-muted);
  font-size: 11px;
}

.composer {
  width: 100%;
}

.file-input {
  display: none;
}

.attachment-strip {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding: 4px 2px 10px;
}

.attachment-item {
  position: relative;
  width: 58px;
  height: 58px;
  border: 1px solid var(--dt-line);
  border-radius: 9px;
  overflow: hidden;
  background: var(--dt-hover);
}

.attachment-item img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.attachment-remove {
  position: absolute;
  top: 2px;
  right: 2px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 17px;
  height: 17px;
  border: 0;
  border-radius: 50%;
  background: rgba(16, 24, 40, 0.66);
  color: #fff;
  font-size: 9px;
  cursor: pointer;
}

.attachment-uploading {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 58px;
  padding: 0 12px;
  border: 1px dashed var(--dt-line);
  border-radius: 9px;
  color: var(--dt-text-faint);
  font-size: 11px;
}

.composer-box {
  border: 1px solid var(--dt-line);
  border-radius: 14px;
  background: var(--dt-surface);
  box-shadow: 0 6px 18px rgba(16, 24, 40, 0.05);
  padding: 14px 16px 12px;
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}

.composer-box:focus-within {
  border-color: var(--dt-focus-ring);
  box-shadow: 0 0 0 2px rgba(201, 212, 255, 0.55), 0 8px 20px rgba(16, 24, 40, 0.06);
}

.composer-input {
  display: block;
  width: 100%;
  min-height: 52px;
  max-height: 192px;
  border: none;
  outline: none;
  resize: none;
  background: transparent;
  color: var(--dt-text);
  font-family: inherit;
  font-size: 13.6px;
  line-height: 24px;
  padding: 0;
}

.composer-input::placeholder {
  color: var(--dt-text-faint);
}

/* 记忆开关：开启时主色高亮，关闭时与普通图标一致，一眼能看出状态 */
.memory-btn.on {
  color: var(--dt-brand);
  background: color-mix(in srgb, var(--dt-brand) 12%, transparent);
}

.memory-btn.on:hover {
  background: color-mix(in srgb, var(--dt-brand) 18%, transparent);
}

.composer-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-top: 8px;
}

.toolbar-left,
.toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--dt-text-muted);
  font-size: 16px;
  cursor: pointer;
}

.send-btn-interject {
  background: var(--dt-brand-soft);
  color: var(--dt-brand);
}

.icon-btn:disabled {
  color: var(--dt-text-disabled);
  cursor: not-allowed;
}

.send-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  border: none;
  border-radius: 50%;
  background: var(--dt-brand);
  color: #fff;
  font-size: 15px;
  cursor: pointer;
  transition: background 0.16s ease, transform 0.16s ease;
}

.send-btn:hover:not(:disabled) {
  background: var(--dt-brand-hover);
  transform: translateY(-1px);
}

.send-btn:disabled {
  background: #dbe2f8;
  color: #fff;
  cursor: not-allowed;
}

.stop-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 12px;
  border: 1px solid #e1e5ee;
  border-radius: 9px;
  background: var(--dt-surface);
  color: var(--dt-text-secondary);
  font-size: 11.8px;
  font-weight: 600;
  cursor: pointer;
}

.stop-btn:hover {
  border-color: var(--dt-focus-ring);
  color: var(--dt-brand-hover);
}

.stop-square {
  width: 9px;
  height: 9px;
  border-radius: 2px;
  background: currentColor;
}

.disclaimer {
  margin: 10px 0 0;
  color: var(--dt-text-faint);
  font-size: 10.2px;
  text-align: center;
}

@media (max-width: 768px) {
  /* iOS Safari 在输入框字号小于 16px 时会自动放大页面；保持 16px 避免聚焦后整页变大 */
  .composer-input {
    min-height: 52px;
    font-size: 16px;
    line-height: 26px;
  }
}

@media (max-width: 640px) {
  .composer-box {
    padding: 12px 12px 10px;
  }

  .model-select {
    width: 126px;
  }
}
</style>
