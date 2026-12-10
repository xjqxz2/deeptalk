/**
 * 「小橘对你的了解」（长期记忆）接口。
 *
 * 记忆由服务端从对话里自动提炼，这里的动作只有查看、纠正、删除与开关——
 * 和存储管理一样，不让它变成手工录入面板（手工录入的东西模型未必会用）。
 */
import { del, get, patch, put } from '@deeptalk/shared'

/** 记忆类别。 */
export type MemoryKind =
  | 'style'
  | 'profile'
  | 'project'
  | 'routine'
  | 'preference'
  | 'relation'
  | 'other'

/** 一条记忆。 */
export interface MemoryItem {
  id: number
  kind: MemoryKind
  text: string
  /** 用户手动改过或固定的，自动淘汰时不动 */
  pinned: boolean
  source_conversation_id: number
  created_at: string
  updated_at: string
}

/** 列表与开关状态。 */
export interface MemoryList {
  items: MemoryItem[]
  /** 自动学习开关 */
  enabled: boolean
  /** 对话中注入开关 */
  inject: boolean
  last_run?: string
  last_error?: string
}

/** 拉取记忆列表。 */
export function listMemories(): Promise<MemoryList> {
  return get<MemoryList>('/c/memory')
}

/** 修正一条记忆。 */
export function updateMemory(id: number, text: string, kind?: MemoryKind): Promise<{ ok: boolean }> {
  return patch<{ ok: boolean }>(`/c/memory/${id}`, { text, kind })
}

/** 删除一条记忆。 */
export function deleteMemory(id: number): Promise<{ ok: boolean }> {
  return del<{ ok: boolean }>(`/c/memory/${id}`)
}

/** 开关自动学习。 */
export function setMemoryEnabled(enabled: boolean): Promise<{ enabled: boolean }> {
  return put<{ enabled: boolean }>('/c/memory/settings', { enabled })
}

/** 只读开关状态（输入框上的记忆按钮用，不需要拉全部记忆）。 */
export function fetchMemoryState(): Promise<{ enabled: boolean; inject: boolean }> {
  return get<{ enabled: boolean; inject: boolean }>('/c/memory/state')
}

/** 开关「对话中注入记忆」。 */
export function setMemoryInject(inject: boolean): Promise<{ inject: boolean }> {
  return put<{ inject: boolean }>('/c/memory/settings', { inject })
}
