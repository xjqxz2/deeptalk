/**
 * C 端「存储管理」接口（用户私有存储 user_store）。
 *
 * 说明：
 * - 存储内容由小橘在对话里通过 user_store 工具写入（MCP 的 Cookie / Token、API Key 等），
 *   前端只有「看」和「删」两个动作，没有写入接口，避免这里被当成通用网盘；
 * - 列表接口只返回键名、大小、备注与总量，不返回明文；要看值必须单独调详情接口；
 * - 键名允许 `.`、`_`、`:`、`-`、`/`；含 `/` 的键放进路径会被 Gin 按解码后的
 *   Path 拆段而 404，所以详情与删除都走 `?key=` 查询参数（query 同样参与签名）；
 * - 所有请求都走 @deeptalk/shared 的封装（含签名与自愈），页面不直接 fetch。
 */
import { del, get } from '@deeptalk/shared'
import type { StoreEntry, StoreUsage } from '@deeptalk/shared'

/**
 * 存储详情（GET /c/store/entry?key=... 的返回值）。
 * 只有详情接口会带明文值，字段与服务端控制器一一对应。
 */
export interface StoreValue {
  /** 键名 */
  key: string
  /** 明文值（可能是 Cookie / Token，前端默认遮住） */
  value: string
  /** 备注，可能为空串 */
  note: string
}

/**
 * 存储列表与用量。
 * 服务端按更新时间倒序返回，前端不再二次排序；列表里没有明文值。
 */
export function listStore(): Promise<{ items: StoreEntry[]; usage: StoreUsage }> {
  return get<{ items: StoreEntry[]; usage: StoreUsage }>('/c/store')
}

/**
 * 读取某条记录的明文值。
 * 键名走查询参数，必须编码：键里可能有 `/`、`:` 这类会破坏 URL 的字符。
 */
export function getStoreValue(key: string): Promise<StoreValue> {
  return get<StoreValue>(`/c/store/entry?key=${encodeURIComponent(key)}`)
}

/**
 * 删除某条记录，服务端返回 null。
 * 删完由页面就地移除该行并同步用量，不再整表重拉。
 */
export function deleteStoreEntry(key: string): Promise<null> {
  return del<null>(`/c/store/entry?key=${encodeURIComponent(key)}`)
}
