/**
 * C 端「个人 MCP 与 Skill」接口（SPEC v1.1.0）。
 * 说明：所有请求都走 @deeptalk/shared 的封装（含签名与自愈），页面不直接 fetch。
 * 服务端强制按当前登录用户过滤，这里不需要（也不能）传 user id。
 */
import { del, get, patch, post, upload } from '@deeptalk/shared'
import type {
  MCPServerPayload,
  PersonalMCPServer,
  PersonalQuota,
  PersonalSkill,
  SkillPayload,
} from '@deeptalk/shared'

/** 读取配额：MCP / Skill 的已用与上限，limit 为 -1 表示不限。 */
export function fetchPersonalQuota(): Promise<PersonalQuota> {
  return get<PersonalQuota>('/c/personal/quota')
}

/** MCP 服务器列表（按创建时间倒序）。 */
export function listMCPServers(): Promise<{ items: PersonalMCPServer[] }> {
  return get<{ items: PersonalMCPServer[] }>('/c/personal/mcp')
}

/** 新建 MCP 服务器；超配额会抛 1007，重名抛 1005。 */
export function createMCPServer(payload: MCPServerPayload): Promise<{ server: PersonalMCPServer }> {
  return post<{ server: PersonalMCPServer }>('/c/personal/mcp', payload)
}

/** 修改 MCP 服务器；只传要改的字段（headers 一旦传入即整体覆盖）。 */
export function updateMCPServer(id: number, payload: MCPServerPayload): Promise<{ server: PersonalMCPServer }> {
  return patch<{ server: PersonalMCPServer }>(`/c/personal/mcp/${id}`, payload)
}

/** 物理删除 MCP 服务器，服务端不留软删除记录。 */
export function deleteMCPServer(id: number): Promise<null> {
  return del<null>(`/c/personal/mcp/${id}`)
}

/** 立即探测 MCP 服务器，返回工具名列表；连接失败时抛出的错误可直接展示。 */
export function testMCPServer(id: number): Promise<{ tools: string[] }> {
  return post<{ tools: string[] }>(`/c/personal/mcp/${id}/test`)
}

/** Skill 列表（正文不下发）。 */
export function listSkills(): Promise<{ items: PersonalSkill[] }> {
  return get<{ items: PersonalSkill[] }>('/c/personal/skills')
}

/**
 * 上传 .zip 生成 Skill。
 * 说明：字段名固定为 file；multipart 上传跳过签名，upload() 已处理好凭证与错误信封。
 */
export function uploadSkill(file: File): Promise<{ skill: PersonalSkill }> {
  const form = new FormData()
  form.append('file', file, file.name)
  return upload<{ skill: PersonalSkill }>('/c/personal/skills', form)
}

/** 修改 Skill：改名或开关。 */
export function updateSkill(id: number, payload: SkillPayload): Promise<{ skill: PersonalSkill }> {
  return patch<{ skill: PersonalSkill }>(`/c/personal/skills/${id}`, payload)
}

/** 物理删除 Skill。 */
export function deleteSkill(id: number): Promise<null> {
  return del<null>(`/c/personal/skills/${id}`)
}
