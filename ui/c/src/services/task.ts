/**
 * C 端「定时任务」接口。
 *
 * 说明：
 * - 任务只能由小橘在对话里创建，前端只负责查看、停止与删除，没有新建接口；
 * - 所有请求都走 @deeptalk/shared 的封装（含签名与自愈），页面不直接 fetch；
 * - 服务端强制按当前登录用户过滤，这里不需要（也不能）传 user id。
 */
import { del, get, post } from '@deeptalk/shared'
import type { ScheduledTask, ScheduledTaskRun } from '@deeptalk/shared'

/** 任务列表；服务端按创建时间倒序返回，前端不再二次排序。 */
export function listTasks(): Promise<{ items: ScheduledTask[] }> {
  return get<{ items: ScheduledTask[] }>('/c/tasks')
}

/** 任务详情：task 为最新任务快照，runs 为最近 20 条执行记录。 */
export function getTask(id: number): Promise<{ task: ScheduledTask; runs: ScheduledTaskRun[] }> {
  return get<{ task: ScheduledTask; runs: ScheduledTaskRun[] }>(`/c/tasks/${id}`)
}

/** 手动停止任务；返回停止后的任务（status=terminated、terminated_reason=manual）。 */
export function stopTask(id: number): Promise<{ task: ScheduledTask }> {
  return post<{ task: ScheduledTask }>(`/c/tasks/${id}/stop`)
}

/** 物理删除任务及其执行记录，服务端不留软删除数据。 */
export function deleteTask(id: number): Promise<null> {
  return del<null>(`/c/tasks/${id}`)
}
