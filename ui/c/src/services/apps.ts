/**
 * C 端「应用列表」接口（AI_APP / deepapps）。
 *
 * 说明：
 * - 应用跑在 deepapps 的容器里，deeptalk 不落库，列表是实时向管理器要的投影；
 * - 管理器不可用时服务端返回 200 + `enabled=false` + `message`，不抛错，
 *   因为应用面板是可选的，不该让用户看到一屏红色错误；
 * - 所有请求都走 @deeptalk/shared 的封装（含签名与自愈），页面不直接 fetch。
 */
import { del, get, patch, post } from '@deeptalk/shared'

/** 应用列表里的一行，字段与服务端 deepapps.AppSummary 一一对应。 */
export interface AppSummary {
  /** 应用 ID（app_ 前缀的短串） */
  app_id: string
  /** 展示名 */
  name: string
  /** 类型：static / node / python / go */
  kind: string
  /** 状态：running / stopped / building / failed / recycled，可能为空 */
  status: string
  /** 版本号，0 表示未知 */
  revision: number
  /** 面板里 iframe 用的相对地址，形如 /apps/<id>/ */
  url: string
  /** 容器信息（ip:port），可能为空 */
  detail: string
}

/** 应用列表响应。 */
export interface AppListResult {
  /** 应用列表；管理器不可用时为空数组 */
  items: AppSummary[]
  /** 应用能力是否启用（deepapps 是否可用） */
  enabled: boolean
  /** 降级原因，正常时没有该字段 */
  message?: string
}

/** 拉取当前用户的应用列表。 */
export function listApps(): Promise<AppListResult> {
  return get<AppListResult>('/c/apps')
}

/**
 * 重命名应用。
 * deepapps 没有改名能力，这里改的是**小橘里的显示名**，只影响面板与列表，
 * 不影响应用本身；传空串表示恢复原名。
 */
export function renameApp(appId: string, name: string): Promise<{ app_id: string; name: string }> {
  return patch(`/c/apps/${appId}`, { name })
}

/** 删除应用（容器 + 数据卷 + 镜像 + 源码），不可恢复。 */
export function deleteApp(appId: string): Promise<{ app_id: string; deleted: boolean }> {
  return del(`/c/apps/${appId}`)
}

/** 停止应用（容器停掉，可再启动）。 */
export function stopApp(appId: string): Promise<{ app_id: string; stopped: boolean }> {
  return post(`/c/apps/${appId}/stop`, {})
}

/** 启动应用。 */
export function startApp(appId: string): Promise<{ app_id: string; started: boolean }> {
  return post(`/c/apps/${appId}/start`, {})
}
