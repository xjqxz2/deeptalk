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
import { fetchSpeechConfig } from '@/services/speech'
import { useVoiceInput } from '@/composables/useVoiceInput'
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

/**
 * 语音输入：微信式按住说话——输入框可切换成整块「按住 说话」大按钮（覆盖输入框），
 * 按住说话、上滑取消、松开转成文字插回输入框。录音在浏览器内转 16 kHz WAV
 * → 服务端 DeepSeek ASR 转写 → 插入草稿。
 * 是否显示麦克风由后台是否配置了语音 Key 决定（/c/speech/config）。
 * 语音输入只给触屏设备（手机 / PWA）：PC 端主指针是鼠标，不显示入口也不拉语音配置。
 */
/** 后台是否已配置语音 Key（来自 /c/speech/config）。 */
const speechEnabled = ref(false)
/**
 * 是否触屏设备：按主指针是否为粗略指针判断，而不是窗口宽度。
 * 手机横屏可能宽于 768、PC 窄窗口小于 768，用宽度判断会把两端都搞反。
 */
function detectTouchPrimary(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false
  return window.matchMedia('(pointer: coarse)').matches
}
const touchPrimary = ref(detectTouchPrimary())
/** 语音入口是否可用：触屏设备 + 后台已配置 Key；PC 端恒为 false。 */
const voiceAvailable = computed(() => speechEnabled.value && touchPrimary.value)
/**
 * 是否处于语音模式：true 时用整块「按住 说话」大按钮替换输入框（微信式），
 * false 时显示普通文字输入框；转写成功会自动切回文字模式并把文字插回输入框。
 */
const voiceMode = ref(false)
/** 进入语音模式前输入框的光标/选区，用于语音文字插回原位置，以及切回文字时恢复光标。 */
const voiceCaret = ref<{ start: number; end: number } | null>(null)
/** 按住说话大按钮引用：按住时做指针捕获，松手/取消时释放。 */
const voiceButton = ref<HTMLButtonElement | null>(null)
/** 按住手势进行中（含等待麦克风授权阶段）；用来显示遮罩与禁止发送。 */
const pressing = ref(false)
/** 是否已上滑进入取消区：松手取消；下滑回到阈值内恢复转文字。 */
const cancelArmed = ref(false)
/** 上滑取消阈值（px）：按住点往上滑超过它进入取消区（微信式「上滑取消」）。 */
const VOICE_CANCEL_DISTANCE = 60
/** 录音短于该时长（ms）当作误触，取消且不发出转写请求（避免白烧识别请求）。 */
const MIN_VOICE_MS = 300
/** 当前按住来源：pointer（触屏/鼠标）或 key（键盘无障碍）；null 表示未按住。 */
let pressSource: 'pointer' | 'key' | null = null
/** 按住起点的屏幕 Y 坐标，用于计算上滑距离。 */
let pressStartY = 0
/** 当前按住的指针 ID；多指触摸时只认第一根手指。 */
let activePointerId: number | null = null
/** 录音开始时的插入位置与基准草稿；识别回来后草稿没变就插回原光标，变了就按当前光标。 */
const voiceRange = ref<{ start: number; end: number; base: string } | null>(null)
const {
  phase: voicePhase,
  elapsedMs: voiceElapsedMs,
  clock: voiceClock,
  waveBars: voiceBars,
  waveLevel: voiceLevel,
  prime: primeVoice,
  start: startVoice,
  stop: stopVoice,
  cancel: cancelVoice,
} = useVoiceInput({
  onText: (text) => handleVoiceText(text),
  onError: (voiceMessage) => {
    voiceRange.value = null
    // 出错时结束按住手势，避免遮罩与 window 监听残留
    endPress()
    cancelArmed.value = false
    message.error(voiceMessage)
  },
})

/** 语音遮罩：按住（含开启麦克风）/ 录音 / 识别中都显示。 */
const voiceOverlayVisible = computed(() => pressing.value || voicePhase.value !== 'idle')
/** 点击话筒后正在等待系统麦克风授权确认（防止重复触发权限弹窗）。 */
const voicePreparing = ref(false)

/** 语音模式大按钮文案：随按住 / 取消 / 识别状态变化（微信式「按住 说话」→「松开 转文字」）。 */
const holdTalkLabel = computed(() => {
  if (voicePhase.value === 'transcribing') return '正在识别语音…'
  if (pressing.value) return cancelArmed.value ? '松开 取消' : '松开 转文字'
  return '按住 说话'
})

/**
 * 把 0..1 的声波音量映射成柱子的缩放比。
 * 静音也保留 14% 的最小高度（一排小圆点），避免画面看起来像卡死。
 */
function voiceBarTransform(value: number): string {
  const level = Math.min(1, Math.max(0, Number.isFinite(value) ? value : 0))
  return `scaleY(${(0.14 + level * 0.86).toFixed(2)})`
}

const canSend = computed(
  () =>
    (props.text.trim().length > 0 || (props.attachments?.length ?? 0) > 0) &&
    !props.uploading &&
    !props.disabled &&
    // 语音模式下输入框被大按钮覆盖，发送按钮隐藏；这里再兜一层避免误触发送
    !voiceMode.value &&
    // 按住/录音/识别期间不允许发送，避免把半截内容发出去或与转写结果抢输入框
    !pressing.value &&
    voicePhase.value === 'idle',
)

/** 语音模式切换按钮的提示文案。 */
const voiceButtonTitle = computed(() => {
  if (voicePreparing.value) return '正在请求麦克风权限…'
  if (voiceMode.value) return '切换回键盘输入'
  return '切换到语音输入（按住说话）'
})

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

/** 粘贴：图片改成上传附件，文本仍走浏览器默认粘贴；iOS 粘贴后补一次焦点恢复。 */
function onPaste(event: ClipboardEvent): void {
  const files = Array.from(event.clipboardData?.files ?? []).filter((file) => file.type.startsWith('image/'))
  if (files.length) {
    event.preventDefault()
    emit('add-files', files)
    return
  }
  const element = event.currentTarget as HTMLTextAreaElement | null
  if (element) restoreFocusAfterPaste(element)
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
  if (voicePhase.value !== 'idle' || pressing.value) return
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

/** 读取语音输入开关；未配置 Key 或接口异常时隐藏麦克风（不报错）。 */
async function loadSpeechConfig(): Promise<void> {
  // PC 端不需要语音输入：不显示入口，也不发 /c/speech/config 请求
  if (!touchPrimary.value) return
  try {
    const config = await fetchSpeechConfig()
    speechEnabled.value = config.enabled
  } catch {
    speechEnabled.value = false
  }
}

/**
 * 切换「文字输入 / 按住说话」模式（微信式）：
 * - 进入语音模式：记下当前光标，收起键盘，输入框换成整块「按住 说话」按钮；
 * - 切回文字模式：恢复输入框，聚焦并把光标放回原选区。
 * 按住 / 录音 / 识别中不允许切换，避免打断麦克风与上传。
 * 进入语音模式前先在「点击话筒」这个用户手势里预申请麦克风权限：
 * iOS PWA 每次重开都要重新确认一次，放在点击时弹系统确认框，就不会打断后面的按住手势。
 */
async function toggleVoiceMode(): Promise<void> {
  if (!voiceAvailable.value || props.disabled || props.uploading) return
  if (pressing.value || voicePhase.value !== 'idle' || voicePreparing.value) return
  if (voiceMode.value) {
    voiceMode.value = false
    const caret = voiceCaret.value
    voiceCaret.value = null
    nextTick(() => {
      const target = textarea.value
      if (!target) return
      target.focus()
      const start = Math.min(caret?.start ?? draft.value.length, draft.value.length)
      const end = Math.max(start, Math.min(caret?.end ?? start, draft.value.length))
      try {
        target.setSelectionRange(start, end)
      } catch {
        // 个别移动浏览器在聚焦动画中设置选区会抛错；已聚焦即可
      }
      resize()
    })
    return
  }
  // 必须在点击调用栈里直接触发 getUserMedia：primeVoice 的第一个 await 就是权限请求
  voicePreparing.value = true
  try {
    const result = await primeVoice()
    if (!result.ok) {
      message.error(result.message || '无法开启麦克风，请检查麦克风权限后重试')
      return
    }
    if (props.disabled || props.uploading) return
    const element = textarea.value
    const start = Math.min(element?.selectionStart ?? draft.value.length, draft.value.length)
    const end = Math.max(start, Math.min(element?.selectionEnd ?? start, draft.value.length))
    voiceCaret.value = { start, end }
    // 进入语音模式先收起键盘，给大按钮和遮罩让出屏幕
    element?.blur()
    voiceMode.value = true
  } finally {
    voicePreparing.value = false
  }
}

/**
 * 按住说话（微信式交互）：
 * - 按住大按钮开始录音（必须在用户手势的调用栈里，getUserMedia 需要手势）；
 * - 按住期间上滑超过阈值进入取消区（再下滑回来可恢复），松手时在取消区则取消；
 * - 松手不在取消区则结束录音并转写，文字插回原光标位置；
 * - 识别中遮罩提供「取消识别」按钮（abort 上传），识别/转写成功后自动收起。
 * 同时支持键盘：空格/回车按住说话，Esc/↑ 进入取消区，↓ 退出取消区。
 */
/** 记录按住时的插入位置：文字模式下取输入框实时选区，语音模式下用进入前的选区。 */
function captureVoiceRange(): void {
  const element = textarea.value
  const fallback = voiceCaret.value ?? { start: draft.value.length, end: draft.value.length }
  const start = Math.min(element?.selectionStart ?? fallback.start, draft.value.length)
  const end = Math.max(start, Math.min(element?.selectionEnd ?? fallback.end, draft.value.length))
  voiceRange.value = { start, end, base: draft.value }
}

/** 移除按住手势挂上的全局监听（仅 pointer 按住时挂过）。 */
function detachPressListeners(): void {
  window.removeEventListener('pointermove', onVoicePointerMove)
  window.removeEventListener('pointerup', onVoicePointerUp)
  window.removeEventListener('pointercancel', onVoicePointerCancel)
  window.removeEventListener('blur', onVoiceWindowBlur)
}

/** 结束一次按住手势：清理监听、指针捕获与按下标志（不决定转写或取消）。 */
function endPress(): void {
  detachPressListeners()
  if (activePointerId !== null) {
    try {
      voiceButton.value?.releasePointerCapture?.(activePointerId)
    } catch {
      // 指针可能已被浏览器释放或不在捕获中，忽略即可
    }
    activePointerId = null
  }
  pressing.value = false
  pressSource = null
}

/** 开始一次按住：记录插入点、收起键盘、挂全局监听并启动录音。 */
function beginPress(source: 'pointer' | 'key'): void {
  if (!voiceAvailable.value || props.disabled || props.uploading || pressing.value) return
  if (voicePhase.value !== 'idle') return
  captureVoiceRange()
  // 收音时收起键盘，避免键盘占位与输入法状态干扰；识别完成后再聚焦回来
  textarea.value?.blur()
  pressSource = source
  pressing.value = true
  cancelArmed.value = false
  if (source === 'pointer') {
    window.addEventListener('pointermove', onVoicePointerMove, { passive: false })
    window.addEventListener('pointerup', onVoicePointerUp)
    window.addEventListener('pointercancel', onVoicePointerCancel)
    window.addEventListener('blur', onVoiceWindowBlur)
  }
  void startVoice()
}

/** 指针按下麦克风：捕获指针并开始按住录音。 */
function onVoicePointerDown(event: PointerEvent): void {
  if (event.pointerType === 'mouse' && event.button !== 0) return
  if (!voiceAvailable.value || props.disabled || props.uploading || pressing.value || voicePhase.value !== 'idle') return
  // 阻止后续 mouse 事件、焦点变化与长按菜单；触摸端滚动由 CSS touch-action: none 禁止
  event.preventDefault()
  pressStartY = event.clientY
  activePointerId = event.pointerId
  try {
    ;(event.currentTarget as HTMLElement | null)?.setPointerCapture?.(event.pointerId)
  } catch {
    // 个别浏览器不支持 pointer capture；window 监听仍能收到移动与松开
  }
  beginPress('pointer')
}

/** 指针移动：上滑超过阈值进入取消区，滑回阈值内恢复可转文字。 */
function onVoicePointerMove(event: PointerEvent): void {
  if (pressSource !== 'pointer' || activePointerId === null || event.pointerId !== activePointerId) return
  const next = pressStartY - event.clientY >= VOICE_CANCEL_DISTANCE
  if (next !== cancelArmed.value) {
    cancelArmed.value = next
    try {
      navigator.vibrate?.(next ? 15 : 8)
    } catch {
      // 不支持震动的浏览器（iOS Safari）忽略即可
    }
  }
  // 进入取消区后阻止页面上滑跟随（触摸端 touch-action: none 已禁止；这里兜底鼠标/旧浏览器）
  if (next && event.cancelable) event.preventDefault()
}

/** 指针松开：按当前是否在取消区决定转写或取消。 */
function onVoicePointerUp(event: PointerEvent): void {
  if (pressSource !== 'pointer' || activePointerId === null || event.pointerId !== activePointerId) return
  finishPress()
}

/** 指针被系统打断（权限弹窗、来电、手势冲突等）：取消，不提交半截录音。 */
function onVoicePointerCancel(event: PointerEvent): void {
  if (pressSource !== 'pointer' || activePointerId === null || event.pointerId !== activePointerId) return
  abortPress()
}

/** 窗口失焦（按住时切走应用 / 鼠标移出窗口松开）：取消录音，避免麦克风一直开着。 */
function onVoiceWindowBlur(): void {
  if (pressing.value) abortPress()
}

/** 松开手指 / 键盘按键：在取消区则取消；否则结束录音并转写。 */
function finishPress(): void {
  const cancelled = cancelArmed.value
  endPress()
  cancelArmed.value = false
  if (cancelled) {
    voiceRange.value = null
    cancelVoice()
    return
  }
  releaseVoice()
}

/** 系统打断 / 失焦：取消本次录音，不产生转写请求。 */
function abortPress(): void {
  if (!pressing.value) return
  endPress()
  cancelArmed.value = false
  voiceRange.value = null
  cancelVoice()
}

/** 松开：有录音就结束并转写；太短当作误触；等待授权时松手就放弃；识别中不因松手取消。 */
function releaseVoice(): void {
  if (voicePhase.value === 'recording') {
    stopVoice()
    // stopVoice 会同步把 elapsedMs 更新为本次真实录音时长；过短说明是误触，取消免得白跑一次识别。
    if (voiceElapsedMs.value < MIN_VOICE_MS) {
      voiceRange.value = null
      cancelVoice()
      message.info('说话时间太短，请按住说话')
    }
    return
  }
  if (voicePhase.value === 'idle') {
    // 还在等待麦克风授权就松手了：放弃这次收音（授权随后通过时轨道也会立刻被释放）
    voiceRange.value = null
    cancelVoice()
  }
  // transcribing：120 秒到点自动结束已进入识别，松手不打断；要取消用遮罩里的「取消识别」
}

/** 取消当前录音或识别（识别中遮罩的按钮），并清掉待插入位置。 */
function cancelVoiceNow(): void {
  voiceRange.value = null
  endPress()
  cancelArmed.value = false
  cancelVoice()
}

/** 键盘按住说话（无障碍）：空格/回车开始，松开结束；Esc/↑ 取消，↓ 恢复。 */
function onVoiceKeydown(event: KeyboardEvent): void {
  if (pressing.value && pressSource === 'key') {
    if (event.key === 'Escape' || event.key === 'ArrowUp') {
      event.preventDefault()
      cancelArmed.value = true
      return
    }
    if (event.key === 'ArrowDown') {
      event.preventDefault()
      cancelArmed.value = false
      return
    }
  }
  if (event.key !== ' ' && event.key !== 'Enter') return
  if (event.repeat || pressing.value) return
  if (!voiceAvailable.value || props.disabled || props.uploading || voicePhase.value !== 'idle') return
  event.preventDefault()
  beginPress('key')
}

/** 键盘松开：空格/回车结束按住。 */
function onVoiceKeyup(event: KeyboardEvent): void {
  if (event.key !== ' ' && event.key !== 'Enter') return
  if (pressSource !== 'key' || !pressing.value) return
  event.preventDefault()
  finishPress()
}

/** 键盘按住时按钮失焦（Tab 切走等）：取消录音，避免麦克风一直开着。 */
function onVoiceButtonBlur(): void {
  if (pressSource === 'key' && pressing.value) abortPress()
}

/**
 * 语音转写成功：先切回文字模式（让用户看到并编辑文字），再插入到记录的原光标位置。
 * 先切模式是为了让 textarea 重新挂载，插入时的聚焦与光标定位才有效。
 */
function handleVoiceText(spoken: string): void {
  voiceMode.value = false
  nextTick(() => insertVoiceText(spoken))
}

/**
 * 把转写文本插入草稿。
 * 录音前记录了插入范围：识别回来时草稿没被别人改过就插回原光标；改过就按当前光标
 * （或追加到末尾），不覆盖录音期间用户新输入的内容。插入后聚焦并把光标放到文本末尾，
 * 用户可直接修改或发送。
 */
function insertVoiceText(spoken: string): void {
  const text = spoken.trim()
  const saved = voiceRange.value
  voiceRange.value = null
  voiceCaret.value = null
  if (!text) return
  const element = textarea.value
  let start = draft.value.length
  let end = start
  if (saved && draft.value === saved.base) {
    start = Math.min(saved.start, draft.value.length)
    end = Math.max(start, Math.min(saved.end, draft.value.length))
  } else if (element && document.activeElement === element) {
    start = Math.min(element.selectionStart ?? start, draft.value.length)
    end = Math.max(start, Math.min(element.selectionEnd ?? start, draft.value.length))
  }
  // 直接改 draft：由下方同步 watch 回写父组件 v-model（与正常输入同一路径）
  draft.value = draft.value.slice(0, start) + text + draft.value.slice(end)
  nextTick(() => {
    const target = textarea.value
    if (!target) return
    target.focus()
    const caret = start + text.length
    try {
      target.setSelectionRange(caret, caret)
    } catch {
      // 个别移动浏览器在聚焦动画中设置选区会抛错；文本已插入，忽略即可
    }
    resize()
  })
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
  // 卸载时移除按住手势的全局监听（录音/上传由 useVoiceInput 的卸载钩子取消并释放）
  detachPressListeners()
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
  void loadSpeechConfig()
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
      <!-- 语音模式：整块「按住 说话」大按钮覆盖输入框（微信式交互），上滑取消、松开转文字 -->
      <button
        v-if="voiceMode"
        ref="voiceButton"
        type="button"
        class="hold-talk-btn"
        :class="{
          'is-pressing': pressing,
          'is-cancel': cancelArmed,
          'is-busy': voicePhase === 'transcribing',
        }"
        :disabled="disabled || uploading"
        :title="holdTalkLabel"
        :aria-label="pressing ? '松开结束并转写，上滑取消' : '按住说话，上滑取消（最多 2 分钟）'"
        :aria-pressed="pressing || voicePhase === 'recording'"
        @pointerdown="onVoicePointerDown"
        @keydown="onVoiceKeydown"
        @keyup="onVoiceKeyup"
        @blur="onVoiceButtonBlur"
        @contextmenu.prevent
        @dragstart.prevent
      >
        <LoadingOutlined v-if="voicePhase === 'transcribing'" spin />
        <CloseOutlined v-else-if="cancelArmed" class="hold-talk-icon" />
        <svg
          v-else
          class="hold-talk-icon"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.8"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <rect x="9" y="3" width="6" height="11" rx="3" />
          <path d="M5 11a7 7 0 0 0 14 0" />
          <path d="M12 18v3" />
        </svg>
        <span>{{ holdTalkLabel }}</span>
      </button>
      <textarea
        v-else
        ref="textarea"
        v-model="draft"
        class="composer-input"
        rows="1"
        :placeholder="placeholder"
        :disabled="disabled"
        aria-label="消息输入框"
        @keydown="onKeydown"
        @paste="onPaste"
        @compositionstart="onCompositionStart"
        @compositionend="onCompositionEnd"
        @blur="onBlur"
      />
      <div class="composer-toolbar">
        <div class="toolbar-left">
          <!-- 语音输入开关：仅当后台配置了 DeepSeek 语音 Key 时显示（/c/speech/config） -->
          <button
            v-if="voiceAvailable"
            class="icon-btn voice-mode-btn"
            :class="{ on: voiceMode }"
            type="button"
            :disabled="disabled || uploading || pressing || voicePhase !== 'idle' || voicePreparing"
            :title="voiceButtonTitle"
            :aria-label="voiceButtonTitle"
            :aria-pressed="voiceMode"
            @click="toggleVoiceMode"
          >
            <LoadingOutlined v-if="voicePreparing" spin />
            <!-- 语音模式显示键盘图标（切回打字），文字模式显示麦克风图标（进入按住说话） -->
            <svg
              v-else-if="voiceMode"
              viewBox="0 0 24 24"
              width="16"
              height="16"
              fill="none"
              stroke="currentColor"
              stroke-width="1.7"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <rect x="2.5" y="6" width="19" height="12" rx="2.5" />
              <path d="M6 10h.01M9.5 10h.01M13 10h.01M16.5 10h.01M6.5 13h.01M10 13h.01M13.5 13h.01M17 13h.01M8 15.8h8" />
            </svg>
            <svg
              v-else
              viewBox="0 0 24 24"
              width="16"
              height="16"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <rect x="9" y="3" width="6" height="11" rx="3" />
              <path d="M5 11a7 7 0 0 0 14 0" />
              <path d="M12 18v3" />
            </svg>
          </button>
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
            v-if="!voiceMode"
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

    <!-- 按住说话遮罩：录音中显示计时与「松开转文字 / 上滑取消」，识别中显示进度并可取消 -->
    <Teleport to="body">
      <div
        v-if="voiceOverlayVisible"
        class="voice-overlay"
        :class="{
          'is-cancel': cancelArmed,
          'is-transcribing': voicePhase === 'transcribing',
        }"
        role="status"
        aria-live="polite"
      >
        <div class="voice-hud">
          <template v-if="voicePhase === 'transcribing'">
            <span class="voice-hud-orb is-busy">
              <LoadingOutlined spin />
            </span>
            <strong class="voice-hud-title">正在识别语音…</strong>
            <span class="voice-hud-tip">识别完成后文字会插入输入框</span>
            <button type="button" class="voice-hud-cancel" @click="cancelVoiceNow">取消识别</button>
          </template>
          <template v-else-if="voicePhase === 'recording'">
            <!-- 实时声波：21 根柱子跟随麦克风音量/频段起伏；上滑到取消区时整体变红 -->
            <div
              class="voice-wave"
              :class="{ 'is-cancel': cancelArmed }"
              :style="{ '--voice-level': voiceLevel.toFixed(2) }"
              aria-hidden="true"
            >
              <span
                v-for="(bar, index) in voiceBars"
                :key="index"
                class="voice-wave-bar"
                :style="{ transform: voiceBarTransform(bar) }"
              />
            </div>
            <strong class="voice-hud-title">{{ cancelArmed ? '松开 取消' : '松开 转文字' }}</strong>
            <span class="voice-hud-timer">{{ voiceClock }}</span>
            <span class="voice-hud-tip" :class="{ 'is-cancel': cancelArmed }">
              <ArrowUpOutlined class="voice-hud-arrow" :class="{ armed: cancelArmed }" />
              {{ cancelArmed ? '下滑回到录音区可继续' : '上滑取消' }}
            </span>
          </template>
          <template v-else>
            <span class="voice-hud-orb is-busy">
              <LoadingOutlined spin />
            </span>
            <strong class="voice-hud-title">正在开启麦克风…</strong>
            <span class="voice-hud-tip">请允许使用麦克风，按住说话</span>
          </template>
        </div>
      </div>
    </Teleport>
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

/* 语音输入：微信式按住说话（上滑取消）遮罩与麦克风按钮（颜色走主题令牌，深色自动适配） */
.voice-overlay {
  position: fixed;
  inset: 0;
  z-index: 1200;
  display: grid;
  place-items: center;
  padding: 24px;
  background: rgba(16, 24, 40, 0.32);
  backdrop-filter: blur(2px);
  pointer-events: none;
}

.voice-hud {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 5px;
  width: min(240px, 78vw);
  padding: 22px 20px 20px;
  border: 1px solid var(--dt-line);
  border-radius: 22px;
  background: var(--dt-surface);
  color: var(--dt-text);
  box-shadow: var(--dt-shadow-float);
  text-align: center;
  pointer-events: auto;
  animation: voice-hud-in 0.16s ease-out;
  transition: border-color 0.16s ease, background 0.16s ease;
}

.voice-overlay.is-cancel .voice-hud {
  border-color: color-mix(in srgb, var(--dt-danger) 45%, var(--dt-line));
  background: var(--dt-danger-soft);
}

/* 实时声波：录音时替代静态圆球，21 根柱子跟随软件分析出的音量与频段起伏 */
.voice-wave {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 3px;
  width: min(200px, 64vw);
  height: 56px;
  margin-bottom: 8px;
  padding: 0 16px;
  border-radius: 999px;
  background: var(--dt-brand-soft);
  box-shadow: 0 0 calc(8px + var(--voice-level, 0) * 22px)
    color-mix(in srgb, var(--dt-brand) 28%, transparent);
  transform: scale(calc(1 + var(--voice-level, 0) * 0.035));
  transition: background 0.16s ease, box-shadow 0.12s linear, transform 0.12s linear;
}

.voice-wave.is-cancel {
  background: var(--dt-danger-soft);
  box-shadow: none;
  transform: none;
}

.voice-wave-bar {
  flex: 1 1 0;
  min-width: 2px;
  max-width: 5px;
  height: 34px;
  border-radius: 999px;
  background: var(--dt-brand);
  transform-origin: center;
  transition: transform 64ms linear, background 0.16s ease;
  will-change: transform;
}

.voice-wave.is-cancel .voice-wave-bar {
  background: var(--dt-danger);
}

.voice-hud-orb {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 64px;
  height: 64px;
  margin-bottom: 6px;
  border-radius: 50%;
  background: var(--dt-brand-soft);
  color: var(--dt-brand);
  transition: background 0.16s ease, color 0.16s ease, transform 0.16s ease;
}

.voice-hud-orb:not(.is-busy):not(.is-cancel) {
  animation: voice-orb-pulse 1.5s ease-in-out infinite;
}

.voice-hud-orb.is-busy {
  font-size: 22px;
}

.voice-hud-orb.is-cancel {
  background: var(--dt-danger);
  color: var(--dt-surface);
  transform: scale(0.94);
}

.voice-hud-title {
  color: var(--dt-text);
  font-size: 16px;
  font-weight: 680;
  line-height: 22px;
  letter-spacing: 0.2px;
}

.voice-overlay.is-cancel .voice-hud-title {
  color: var(--dt-danger-text);
}

.voice-hud-timer {
  color: var(--dt-text-secondary);
  font-size: 13px;
  font-weight: 620;
  font-variant-numeric: tabular-nums;
  line-height: 18px;
}

.voice-overlay.is-cancel .voice-hud-timer {
  color: var(--dt-danger-text);
}

.voice-hud-tip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  margin-top: 4px;
  color: var(--dt-text-faint);
  font-size: 11.5px;
  line-height: 16px;
}

.voice-hud-tip.is-cancel {
  color: var(--dt-danger-text);
}

.voice-hud-arrow {
  font-size: 10px;
  transition: transform 0.16s ease;
}

.voice-hud-arrow.armed {
  transform: rotate(180deg);
}

.voice-hud-cancel {
  margin-top: 10px;
  padding: 7px 18px;
  border: 1px solid var(--dt-line);
  border-radius: 999px;
  background: var(--dt-surface);
  color: var(--dt-text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.voice-hud-cancel:hover {
  border-color: var(--dt-danger);
  color: var(--dt-danger-text);
}

@keyframes voice-hud-in {
  from {
    opacity: 0;
    transform: translateY(6px) scale(0.96);
  }
  to {
    opacity: 1;
    transform: none;
  }
}

@keyframes voice-orb-pulse {
  0%,
  100% {
    box-shadow: 0 0 0 0 color-mix(in srgb, var(--dt-brand) 30%, transparent);
  }
  60% {
    box-shadow: 0 0 0 9px transparent;
  }
}

/* 语音模式切换按钮（工具栏左侧，麦克风/键盘图标） */
.voice-mode-btn {
  color: var(--dt-text-muted);
}

.voice-mode-btn:hover:not(:disabled) {
  color: var(--dt-brand);
  background: var(--dt-hover);
}

.voice-mode-btn.on {
  color: var(--dt-brand);
  background: var(--dt-brand-soft);
}

/* 按住说话大按钮：覆盖输入框，微信式「按住 说话」实体块 */
.hold-talk-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  width: 100%;
  height: 52px;
  margin: 0;
  padding: 0 16px;
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-input);
  background: var(--dt-brand-softer);
  color: var(--dt-text);
  font-family: inherit;
  font-size: 15px;
  font-weight: 660;
  letter-spacing: 0.6px;
  cursor: pointer;
  touch-action: none;
  -webkit-user-select: none;
  user-select: none;
  -webkit-touch-callout: none;
  transition: background 0.16s ease, border-color 0.16s ease, color 0.16s ease, transform 0.12s ease;
}

.hold-talk-btn:hover:not(:disabled) {
  border-color: color-mix(in srgb, var(--dt-brand) 45%, var(--dt-line));
  background: var(--dt-brand-soft);
}

.hold-talk-btn.is-pressing {
  border-color: var(--dt-brand);
  background: var(--dt-brand-soft);
  color: var(--dt-brand-hover);
  transform: scale(0.992);
}

.hold-talk-btn.is-cancel {
  border-color: var(--dt-danger);
  background: var(--dt-danger-soft);
  color: var(--dt-danger-text);
}

.hold-talk-btn.is-busy {
  color: var(--dt-brand);
  background: var(--dt-brand-soft);
}

.hold-talk-btn:disabled {
  border-color: var(--dt-line-soft);
  background: var(--dt-bg);
  color: var(--dt-text-disabled);
  cursor: not-allowed;
}

.hold-talk-icon {
  flex: 0 0 auto;
  font-size: 18px;
}

.hold-talk-btn svg.hold-talk-icon {
  width: 20px;
  height: 20px;
}

@media (prefers-reduced-motion: reduce) {
  .voice-hud,
  .voice-hud-orb,
  .voice-hud-arrow,
  .voice-wave,
  .voice-wave-bar {
    animation: none;
    transition: none;
  }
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
  /* 手机端对齐 DeepSeek 手机网页：大圆角输入卡片 + 柔和阴影 + 更大的触控工具按钮 */
  .composer-box {
    padding: 13px 12px 9px;
    border-color: var(--dt-line-soft);
    border-radius: 24px;
    box-shadow: 0 6px 22px rgba(16, 24, 40, 0.08);
  }

  .composer-box:focus-within {
    border-color: var(--dt-focus-ring);
    box-shadow: 0 0 0 2px rgba(201, 212, 255, 0.5), 0 8px 24px rgba(16, 24, 40, 0.1);
  }

  /* iOS Safari 在输入框字号小于 16px 时会自动放大页面；保持 16px 避免聚焦后整页变大 */
  .composer-input {
    min-height: 48px;
    font-size: 16px;
    line-height: 26px;
  }

  .composer-toolbar {
    gap: 8px;
    margin-top: 4px;
  }

  .toolbar-left,
  .toolbar-right {
    gap: 4px;
  }

  .icon-btn {
    width: 34px;
    height: 34px;
    border-radius: 10px;
    font-size: 17px;
  }

  .send-btn {
    width: 36px;
    height: 36px;
    font-size: 16px;
  }

  .hold-talk-btn {
    height: 52px;
    border-radius: 16px;
    font-size: 16px;
  }

  .disclaimer {
    margin-top: 6px;
    font-size: 10px;
  }
}

@media (max-width: 640px) {
  .model-select {
    /* 留够宽度显示模型名（116px 只剩 "Deepseek-..."）；工具栏左右合计仍有余量 */
    width: 138px;
  }

  /* 模型选择器加大点击区域（原小号下拉只有 24px 高，手指不好点） */
  .model-select :deep(.ant-select-selector) {
    height: 32px !important;
  }

  .model-select :deep(.ant-select-selection-item) {
    line-height: 32px;
  }

  .model-select :deep(.ant-select-arrow) {
    inset-inline-end: 4px;
  }
}

@media (max-width: 360px) {
  /* 小屏手机（320–360px）收紧工具栏，避免模型选择器把发送按钮挤出去 */
  .model-select {
    width: 110px;
  }

  .icon-btn {
    width: 32px;
    height: 32px;
  }

  .toolbar-left,
  .toolbar-right {
    gap: 2px;
  }
}
</style>
