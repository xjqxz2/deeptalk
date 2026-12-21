/**
 * 语音输入（DeepSeek 语音识别 ASR）接口。
 *
 * 录音在浏览器内转成 16 kHz 单声道 16 位 WAV 后走 multipart 上传；服务端校验格式/时长后
 * 调用 DeepSeek /v1/tools/asr 转写并返回文字。multipart 上传与附件同一口径：跳过签名，
 * upload() 已带 Cookie 会话并解包统一信封。
 */
import { get, upload } from '@deeptalk/shared'

/** 语音输入能力开关；未配置 Key 时 enabled=false，输入框隐藏麦克风。 */
export interface SpeechConfig {
  enabled: boolean
}

/** 一次语音转写的结果。 */
export interface SpeechTranscript {
  /** 转写文本（已去首尾空白），直接插入输入框。 */
  text: string
  /** 音频时长（毫秒）。 */
  duration_ms: number
}

/** 查询当前是否可用语音输入。 */
export function fetchSpeechConfig(): Promise<SpeechConfig> {
  return get<SpeechConfig>('/c/speech/config')
}

/**
 * 上传 WAV 录音并转写。
 * @param wav 16 kHz 单声道 16 位 PCM WAV
 * @param signal 取消信号（取消识别时中止上传）
 */
export function transcribeSpeech(wav: Blob, signal?: AbortSignal): Promise<SpeechTranscript> {
  const form = new FormData()
  form.append('file', wav, 'speech.wav')
  return upload<SpeechTranscript>('/c/speech/transcribe', form, signal)
}
