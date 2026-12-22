/**
 * 语音输入组合式逻辑：麦克风采集 → 浏览器内转 16 kHz 单声道 16 位 WAV → 上传转写。
 *
 * 为什么在浏览器内转 WAV：DeepSeek 语音识别只接收 16 位 PCM WAV 或 Ogg Opus，而各浏览器
 * MediaRecorder 的产物不统一（Chrome/Android 是 webm/opus，Safari/iOS 是 mp4/aac），
 * 服务端也没有 ffmpeg；WebAudio 能解码这些容器，再重采样、编码成统一 WAV。
 *
 * 限制与 DeepSeek ASR 对齐：单次最长 120 秒、≤8 MiB、单声道 16 位。录到 120 秒自动停，
 * 编码时再裁剪一次，避免边界误差让 WAV 声明超过 120 秒。
 *
 * 生命周期：组件卸载时自动取消录音 / 中止上传 / 释放麦克风轨道与音频上下文。
 */
import { computed, onBeforeUnmount, ref } from 'vue'
import { ApiError } from '@deeptalk/shared'
import { transcribeSpeech } from '@/services/speech'

/** 录音状态：空闲 / 录音中 / 上传识别中。 */
export type VoicePhase = 'idle' | 'recording' | 'transcribing'

/** 语音输入组合式逻辑的配置。 */
export interface VoiceInputOptions {
  /** 转写成功后的文本（已去首尾空白）；由输入框负责插入草稿。 */
  onText: (text: string) => void
  /** 失败时的用户可读提示；由输入框用 antd message 展示。 */
  onError: (message: string) => void
}

/** 单次录音上限（秒），与 DeepSeek ASR 的最长音频一致。 */
export const MAX_VOICE_SECONDS = 120

/** 编码目标采样率（Hz）。 */
const TARGET_SAMPLE_RATE = 16000
/** 120 秒对应的 16 kHz 采样帧数。 */
const MAX_ENCODED_FRAMES = MAX_VOICE_SECONDS * TARGET_SAMPLE_RATE
/** 声波条数量：HUD 上的实时声波由它驱动，与 Composer 的渲染条数共用同一份数据。 */
export const WAVE_BAR_COUNT = 21
/**
 * 选当前浏览器支持的录音 MIME；都不支持时返回空串让浏览器用默认格式。
 * 只用于喂给 WebAudio 解码，最终统一转 WAV。WebKit/Safari 优先 audio/mp4（AAC）——
 * Safari 的 decodeAudioData 对 mp4/aac 最稳，避免个别版本声明支持 webm 却解不出来。
 */
function pickRecordMime(): string {
  if (typeof MediaRecorder === 'undefined') return ''
  const isWebKit = /iP(ad|hone|od)/.test(navigator.userAgent) || /^((?!chrome|android).)*safari/i.test(navigator.userAgent)
  const candidates = isWebKit
    ? ['audio/mp4', 'audio/webm;codecs=opus', 'audio/webm', 'audio/ogg;codecs=opus']
    : ['audio/webm;codecs=opus', 'audio/webm', 'audio/mp4', 'audio/ogg;codecs=opus']
  for (const mime of candidates) {
    if (MediaRecorder.isTypeSupported(mime)) return mime
  }
  return ''
}

/** 解码录音容器：兼容旧 Safari 的回调写法与新浏览器的 Promise 写法。 */
function decodeAudio(context: AudioContext, data: ArrayBuffer): Promise<AudioBuffer> {
  return new Promise<AudioBuffer>((resolve, reject) => {
    try {
      const maybe = context.decodeAudioData(data, resolve, reject)
      if (maybe && typeof maybe.then === 'function') {
        maybe.then(resolve, reject)
      }
    } catch (error) {
      reject(error)
    }
  })
}

/**
 * 把解码后的音频混成单声道并重采样到 16 kHz。
 * 降采样用区间取平均（简易抗混叠低通），升采样用线性插值；语音识别用足够。
 */
function mixAndResample(buffer: AudioBuffer, targetRate: number): Float32Array {
  const channels: Float32Array[] = []
  for (let channel = 0; channel < buffer.numberOfChannels; channel++) {
    channels.push(buffer.getChannelData(channel))
  }
  const frames = channels[0]?.length ?? 0
  if (!frames) return new Float32Array(0)
  // 多声道取平均：外接麦克风有时只有一个声道有声，不混音会变成半程静音。
  const mono = new Float32Array(frames)
  for (const data of channels) {
    for (let i = 0; i < frames; i++) mono[i] += data[i]
  }
  if (channels.length > 1) {
    const scale = 1 / channels.length
    for (let i = 0; i < frames; i++) mono[i] *= scale
  }
  const sourceRate = buffer.sampleRate
  if (sourceRate === targetRate) return mono
  const ratio = sourceRate / targetRate
  if (ratio > 1) {
    // 降采样：每个输出采样覆盖的源区间取平均。
    const outLen = Math.max(1, Math.floor(frames / ratio))
    const out = new Float32Array(outLen)
    for (let i = 0; i < outLen; i++) {
      const start = Math.floor(i * ratio)
      const end = Math.min(frames, Math.max(start + 1, Math.floor((i + 1) * ratio)))
      let sum = 0
      for (let j = start; j < end; j++) sum += mono[j]
      out[i] = sum / (end - start)
    }
    return out
  }
  // 升采样（少见，例如 8 kHz 蓝牙麦克风）：线性插值。
  const outLen = Math.ceil(frames * targetRate / sourceRate)
  const out = new Float32Array(outLen)
  for (let i = 0; i < outLen; i++) {
    const pos = (i / targetRate) * sourceRate
    const i0 = Math.min(frames - 1, Math.floor(pos))
    const i1 = Math.min(frames - 1, i0 + 1)
    const frac = pos - i0
    out[i] = mono[i0] * (1 - frac) + mono[i1] * frac
  }
  return out
}

/** 把 Float32 样本编码成 16 位 PCM WAV（44 字节标准头，供 DeepSeek ASR 识别）。 */
function encodePCM16Wav(samples: Float32Array, sampleRate: number): Blob {
  const dataSize = samples.length * 2
  const buffer = new ArrayBuffer(44 + dataSize)
  const view = new DataView(buffer)
  const writeText = (offset: number, text: string): void => {
    for (let i = 0; i < text.length; i++) view.setUint8(offset + i, text.charCodeAt(i))
  }
  writeText(0, 'RIFF')
  view.setUint32(4, 36 + dataSize, true)
  writeText(8, 'WAVE')
  writeText(12, 'fmt ')
  view.setUint32(16, 16, true)
  view.setUint16(20, 1, true) // PCM
  view.setUint16(22, 1, true) // 单声道
  view.setUint32(24, sampleRate, true)
  view.setUint32(28, sampleRate * 2, true) // 字节率
  view.setUint16(32, 2, true) // 块对齐
  view.setUint16(34, 16, true) // 位深
  writeText(36, 'data')
  view.setUint32(40, dataSize, true)
  for (let i = 0; i < samples.length; i++) {
    const sample = Math.max(-1, Math.min(1, samples[i]))
    // 负半轴映射到 -32768、正半轴到 32767，避免 1.0 溢出成负值。
    view.setInt16(44 + i * 2, sample < 0 ? Math.round(sample * 0x8000) : Math.round(sample * 0x7fff), true)
  }
  return new Blob([buffer], { type: 'audio/wav' })
}

/** 把浏览器录音转成 16 kHz 单声道 16 位 WAV。context 可为空（内部兜底新建并关闭）。 */
async function convertToWav(recorded: Blob, context: AudioContext | null): Promise<Blob> {
  const arrayBuffer = await recorded.arrayBuffer()
  const owned = !context || context.state === 'closed'
  let ctx = context
  if (!ctx) {
    ctx = new AudioContext()
  }
  try {
    const decoded = await decodeAudio(ctx, arrayBuffer)
    const samples = mixAndResample(decoded, TARGET_SAMPLE_RATE)
    const trimmed = samples.length > MAX_ENCODED_FRAMES ? samples.subarray(0, MAX_ENCODED_FRAMES) : samples
    return encodePCM16Wav(trimmed, TARGET_SAMPLE_RATE)
  } finally {
    if (owned) {
      void ctx.close().catch(() => {})
    }
  }
}

/** 把 getUserMedia 的异常翻译成用户能照着做的提示。 */
function describeMediaError(error: unknown): string {
  const name = error instanceof DOMException ? error.name : ''
  switch (name) {
    case 'NotAllowedError':
    case 'SecurityError':
      return '麦克风权限被拒绝，请在浏览器或系统设置里允许麦克风后重试'
    case 'NotFoundError':
    case 'DevicesNotFoundError':
      return '没有检测到可用的麦克风'
    case 'NotReadableError':
    case 'TrackStartError':
      return '麦克风正被其它应用占用，请关闭后重试'
    default:
      return '无法开启麦克风，请检查麦克风权限后重试'
  }
}

/** 把识别/解码/上传异常翻译成用户可读提示（服务端业务错误直接沿用服务端文案）。 */
function describeVoiceError(error: unknown): string {
  if (error instanceof ApiError) return error.message || '语音识别失败，请稍后重试'
  return '录音处理或识别失败，请重试'
}

/** 预申请麦克风权限的结果：失败时带一条用户能照着做的提示。 */
export interface VoicePrimeResult {
  ok: boolean
  message?: string
}

/** 按统一约束取麦克风流；必须直接放在用户手势的调用栈里（iOS 对 getUserMedia 的硬性要求）。 */
async function openMicStream(): Promise<MediaStream> {
  return navigator.mediaDevices.getUserMedia({
    audio: {
      channelCount: 1,
      echoCancellation: true,
      noiseSuppression: true,
      autoGainControl: true,
    },
    video: false,
  })
}

/** 语音输入状态与动作。 */
export function useVoiceInput(options: VoiceInputOptions) {
  const phase = ref<VoicePhase>('idle')
  const elapsedMs = ref(0)
  /** 实时声波：每个元素 0..1，对应一个频段的音量（静音时为 0，由界面保留最小高度）。 */
  const waveBars = ref<number[]>(new Array<number>(WAVE_BAR_COUNT).fill(0))
  /** 整体音量（0..1），用于 HUD 的呼吸光晕；与声波条同源。 */
  const waveLevel = ref(0)
  /** 录音时长展示（m:ss），上限 2:00。 */
  const clock = computed(() => {
    const total = Math.floor(elapsedMs.value / 1000)
    const minutes = Math.floor(total / 60)
    const seconds = total % 60
    return `${minutes}:${String(seconds).padStart(2, '0')}`
  })

  let session = 0 // 录音会话编号：取消 / 卸载时自增，让过期异步结果失效
  let starting = false // 正在等麦克风授权，防止连点重复弹权限
  let disposed = false
  let stopHandledFor = -1 // 已经进入停止处理的会话号，防止 onstop 与 catch 重复处理
  let stream: MediaStream | null = null
  let recorder: MediaRecorder | null = null
  let chunks: Blob[] = []
  let selectedMime = '' // 本次录音选定的 MIME，给 Blob 类型兜底（旧 Safari 的 recorder.mimeType 可能为空）
  let timer: number | null = null
  let autoStopTimer: number | null = null
  let uploadAbort: AbortController | null = null
  let startedAt = 0
  let audioContext: AudioContext | null = null
  /** 实时声波分析节点：只在录音期间存在，停止/取消时立即断开并释放。 */
  let waveAnalyser: AnalyserNode | null = null
  let waveSource: MediaStreamAudioSourceNode | null = null
  let waveSink: GainNode | null = null
  // 显式标明底层是 ArrayBuffer：getByteFrequencyData / getByteTimeDomainData 不接受 SharedArrayBuffer 泛型
  let waveBins: Uint8Array<ArrayBuffer> | null = null
  let waveTime: Uint8Array<ArrayBuffer> | null = null
  let waveRanges: Array<[number, number]> = []
  let wavePrev: number[] = new Array<number>(WAVE_BAR_COUNT).fill(0)
  let waveRaf = 0
  let waveLastPaint = 0

  /**
   * 开始驱动声波：取麦克风媒体流 → AnalyserNode，低频到高频映射成 WAVE_BAR_COUNT 条。
   *
   * 不把麦克风直接接到扬声器（会啸叫），但经过一个增益为 0 的节点接到 destination：
   * 部分浏览器只处理能到达输出的音频图，这样分析节点才会持续拿到数据。
   * 任何一步失败都静默降级为「无声波但录音正常」，不能让可视化影响语音输入本身。
   */
  function startWaveform(media: MediaStream): void {
    stopWaveform()
    if (!audioContext || audioContext.state === 'closed') return
    try {
      const source = audioContext.createMediaStreamSource(media)
      const analyser = audioContext.createAnalyser()
      analyser.fftSize = 512
      analyser.smoothingTimeConstant = 0.65
      analyser.minDecibels = -88
      analyser.maxDecibels = -18
      const sink = audioContext.createGain()
      sink.gain.value = 0
      source.connect(analyser)
      analyser.connect(sink)
      sink.connect(audioContext.destination)
      waveSource = source
      waveAnalyser = analyser
      waveSink = sink
      waveBins = new Uint8Array(analyser.frequencyBinCount)
      waveTime = new Uint8Array(analyser.fftSize)
      wavePrev = new Array<number>(WAVE_BAR_COUNT).fill(0)
      // 人声能量集中在低频到 5.5kHz：按指数分配频段，低频多给几条、高频少给几条。
      const sampleRate = audioContext.sampleRate
      const nyquist = sampleRate / 2
      const freqAt = (t: number): number => 80 + (5600 - 80) * Math.pow(t, 1.6)
      waveRanges = []
      for (let i = 0; i < WAVE_BAR_COUNT; i++) {
        const startBin = Math.floor((freqAt(i / WAVE_BAR_COUNT) / nyquist) * waveBins.length)
        const endBin = Math.ceil((freqAt((i + 1) / WAVE_BAR_COUNT) / nyquist) * waveBins.length)
        const start = Math.max(1, Math.min(waveBins.length - 1, startBin))
        waveRanges.push([start, Math.max(start + 1, Math.min(waveBins.length, endBin))])
      }
      if (audioContext.state === 'suspended') void audioContext.resume().catch(() => {})
    } catch {
      stopWaveform()
      return
    }

    const tick = (now: number): void => {
      const analyser = waveAnalyser
      const bins = waveBins
      const time = waveTime
      if (!analyser || !bins || !time) return
      waveRaf = window.requestAnimationFrame(tick)
      // 约 30fps：手机端够顺滑，也不会为了 21 条柱子把主线程压满。
      if (now - waveLastPaint < 32) return
      waveLastPaint = now
      analyser.getByteFrequencyData(bins)
      analyser.getByteTimeDomainData(time)
      let sumSq = 0
      for (let i = 0; i < time.length; i++) {
        const centered = (time[i] - 128) / 128
        sumSq += centered * centered
      }
      const rms = Math.sqrt(sumSq / time.length)
      const next = new Array<number>(WAVE_BAR_COUNT)
      for (let i = 0; i < WAVE_BAR_COUNT; i++) {
        const [start, end] = waveRanges[i] ?? [1, 2]
        let sum = 0
        for (let bin = start; bin < end; bin++) sum += bins[bin]
        const raw = sum / Math.max(1, end - start) / 255
        // 原始值偏小：轻度提亮并随整体音量变化，听起来/看起来才像在“响应”。
        const target = Math.min(1, Math.pow(raw, 0.8) * (0.55 + Math.min(1, rms * 4) * 0.9))
        const prev = wavePrev[i]
        // 起音快、回落慢：说话时的跳动更接近常见语音助手声波的手感。
        wavePrev[i] = target > prev ? prev + (target - prev) * 0.62 : prev + (target - prev) * 0.2
        next[i] = Math.round(wavePrev[i] * 1000) / 1000
      }
      waveBars.value = next
      waveLevel.value = Math.round(Math.min(1, rms * 4.5) * 100) / 100
    }
    waveLastPaint = 0
    waveRaf = window.requestAnimationFrame(tick)
  }

  /** 停止声波分析并断开节点；可重复调用。 */
  function stopWaveform(): void {
    if (waveRaf) {
      window.cancelAnimationFrame(waveRaf)
      waveRaf = 0
    }
    try {
      waveSource?.disconnect()
    } catch {
      // 节点已断开时 disconnect 可能抛错，忽略
    }
    try {
      waveAnalyser?.disconnect()
    } catch {
      // 同上
    }
    try {
      waveSink?.disconnect()
    } catch {
      // 同上
    }
    waveSource = null
    waveAnalyser = null
    waveSink = null
    waveBins = null
    waveTime = null
    waveRanges = []
    wavePrev = new Array<number>(WAVE_BAR_COUNT).fill(0)
    if (waveBars.value.some((value) => value !== 0)) {
      waveBars.value = new Array<number>(WAVE_BAR_COUNT).fill(0)
    }
    waveLevel.value = 0
  }

  function clearCaptureTimers(): void {
    if (timer !== null) {
      window.clearInterval(timer)
      timer = null
    }
    if (autoStopTimer !== null) {
      window.clearTimeout(autoStopTimer)
      autoStopTimer = null
    }
  }

  function releaseStream(): void {
    stopWaveform()
    stream?.getTracks().forEach((track) => track.stop())
    stream = null
  }

  function closeAudioContext(): void {
    if (audioContext && audioContext.state !== 'closed') {
      void audioContext.close().catch(() => {})
    }
    audioContext = null
  }

  /** 清理当前会话的采集资源并回到空闲（不改变 session 之外的逻辑）。 */
  function cleanupCapture(): void {
    clearCaptureTimers()
    releaseStream()
    closeAudioContext()
    chunks = []
    uploadAbort?.abort()
    uploadAbort = null
  }

  /** 取消当前会话：让进行中的授权 / 转写 / 上传全部失效并释放资源。 */
  function resetSession(): void {
    session++
    cleanupCapture()
    const current = recorder
    recorder = null
    if (current && current.state !== 'inactive') {
      current.ondataavailable = null
      current.onstop = null
      current.onerror = null
      try {
        current.stop()
      } catch {
        // 已经停止时 stop() 可能抛错，忽略即可
      }
    }
    starting = false
    stopHandledFor = -1
    phase.value = 'idle'
    elapsedMs.value = 0
  }

  /** 开始录音（必须在用户点击的调用栈里调用，getUserMedia 需要用户手势）。 */
  async function start(): Promise<void> {
    if (phase.value !== 'idle' || starting || disposed) return
    const mediaDevices = navigator.mediaDevices
    if (!mediaDevices || typeof mediaDevices.getUserMedia !== 'function' || typeof MediaRecorder === 'undefined') {
      options.onError('当前环境不支持语音输入，请使用 Safari / Chrome 并允许麦克风权限')
      return
    }
    starting = true
    const mySession = ++session
    stopHandledFor = -1
    try {
      // 在用户手势内创建并尝试恢复 AudioContext，避免后续解码录音受自动播放策略影响。
      try {
        if (!audioContext || audioContext.state === 'closed') audioContext = new AudioContext()
        void audioContext.resume().catch(() => {})
      } catch {
        audioContext = null
      }
      let media: MediaStream
      try {
        media = await openMicStream()
      } catch (error) {
        closeAudioContext()
        options.onError(describeMediaError(error))
        return
      }
      if (mySession !== session || disposed) {
        media.getTracks().forEach((track) => track.stop())
        return
      }
      stream = media
      startWaveform(media)
      const mime = pickRecordMime()
      let record: MediaRecorder
      try {
        record = mime ? new MediaRecorder(media, { mimeType: mime }) : new MediaRecorder(media)
      } catch {
        try {
          record = new MediaRecorder(media)
        } catch {
          releaseStream()
          closeAudioContext()
          options.onError('无法开始录音，请重试')
          return
        }
      }
      recorder = record
      selectedMime = mime
      chunks = []
      record.ondataavailable = (event: BlobEvent) => {
        if (event.data && event.data.size > 0) chunks.push(event.data)
      }
      record.onstop = () => {
        void handleStopped(mySession)
      }
      record.onerror = () => {
        if (mySession !== session || disposed) return
        options.onError('录音过程中出错，请重试')
        resetSession()
      }
      startedAt = Date.now()
      elapsedMs.value = 0
      phase.value = 'recording'
      timer = window.setInterval(() => {
        elapsedMs.value = Math.min(Date.now() - startedAt, MAX_VOICE_SECONDS * 1000)
      }, 200)
      // 到 2 分钟自动结束并转写，避免用户忘记点停止导致音频超限。
      autoStopTimer = window.setTimeout(() => {
        if (phase.value === 'recording') stop()
      }, MAX_VOICE_SECONDS * 1000)
      record.start()
    } finally {
      starting = false
    }
  }

  /** 结束录音并开始转写（录音中再次点麦克风时调用）。 */
  function stop(): void {
    if (phase.value !== 'recording') return
    clearCaptureTimers()
    elapsedMs.value = Math.min(Date.now() - startedAt, MAX_VOICE_SECONDS * 1000)
    const current = recorder
    if (!current || current.state === 'inactive') {
      void handleStopped(session)
      return
    }
    phase.value = 'transcribing'
    try {
      current.stop()
    } catch {
      void handleStopped(session)
    }
  }

  /** 录音停止后：组装音频 → 转 WAV → 上传转写 → 回调文本。 */
  async function handleStopped(mySession: number): Promise<void> {
    if (mySession !== session || disposed || stopHandledFor === mySession) return
    stopHandledFor = mySession
    clearCaptureTimers()
    releaseStream()
    const current = recorder
    recorder = null
    const recorded = new Blob(chunks, { type: current?.mimeType || selectedMime || 'audio/webm' })
    chunks = []
    if (recorded.size === 0) {
      closeAudioContext()
      if (mySession === session) {
        phase.value = 'idle'
        elapsedMs.value = 0
      }
      options.onError('没有录到声音，请重试')
      return
    }
    phase.value = 'transcribing'
    try {
      const wav = await convertToWav(recorded, audioContext)
      if (mySession !== session || disposed) return
      const controller = new AbortController()
      uploadAbort = controller
      const result = await transcribeSpeech(wav, controller.signal)
      if (mySession !== session || disposed) return
      const text = (result.text ?? '').trim()
      if (!text) {
        options.onError('没有识别到语音内容，请靠近麦克风再试一次')
        return
      }
      options.onText(text)
    } catch (error) {
      if (mySession !== session || disposed) return
      if (error instanceof DOMException && error.name === 'AbortError') return
      options.onError(describeVoiceError(error))
    } finally {
      if (mySession === session && !disposed) {
        uploadAbort = null
        closeAudioContext()
        phase.value = 'idle'
        elapsedMs.value = 0
      }
    }
  }

  /** 取消录音或识别：不保存任何结果，立即回到空闲。 */
  function cancel(): void {
    if (phase.value === 'idle' && !starting && !recorder && !uploadAbort) return
    resetSession()
  }

  /**
   * 预申请麦克风权限：点击话筒、还没按住说话时先触发系统授权确认框。
   *
   * 为什么要单独预申请：授权弹窗会打断按住手势（pointercancel），如果等到按住才弹，
   * 用户允许后还得再按住一次。放到「点击话筒」这一步，弹窗结束后直接进入语音模式，
   * 按住即可录音。注意：本函数第一个 await 就是 getUserMedia，调用方不能在它之前
   * 再 await 权限查询之类的异步操作，否则 iOS 会认为不在用户手势里而拒绝弹窗。
   * 拿到授权后立刻释放轨道，不提前占用麦克风；同一次页面打开内后续取流不会再弹。
   */
  async function prime(): Promise<VoicePrimeResult> {
    if (
      typeof navigator === 'undefined' ||
      !navigator.mediaDevices ||
      typeof navigator.mediaDevices.getUserMedia !== 'function'
    ) {
      return { ok: false, message: '当前环境不支持语音输入，请使用 Safari / Chrome 并允许麦克风权限' }
    }
    try {
      const media = await openMicStream()
      media.getTracks().forEach((track) => track.stop())
      return { ok: true }
    } catch (error) {
      return { ok: false, message: describeMediaError(error) }
    }
  }

  onBeforeUnmount(() => {
    disposed = true
    resetSession()
  })

  return { phase, elapsedMs, clock, waveBars, waveLevel, prime, start, stop, cancel }
}
