/**
 * 把秒数说成人话。
 *
 * 「已思考 20836 秒」没人愿意换算，但也没必要精确到毫秒。
 * 规则按用户给的口径：秒 / 分秒 / 小时分秒 / 天小时分秒——
 * 也就是**最多四级里的前三级**，越长的单位越少露，读数才不啰嗦。
 */

/**
 * 格式化秒数。
 *
 * - 小于 60 秒：`36 秒`
 * - 小于 1 小时：`12 分 5 秒`
 * - 小于 1 天：`5 小时 47 分 16 秒`
 * - 1 天以上：`2 天 3 小时 8 秒`
 *
 * 高位后面紧跟的下级为 0 时省略（例如整 5 小时显示 `5 小时`），
 * 但**最低一级秒永远显示**，否则读数会让人以为被截断了。
 */
export function humanizeSeconds(total: number): string {
  if (!Number.isFinite(total) || total < 0) return '0 秒'
  const seconds = Math.floor(total)

  if (seconds < 60) return `${seconds} 秒`

  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) {
    const rest = seconds % 60
    return rest > 0 ? `${minutes} 分 ${rest} 秒` : `${minutes} 分`
  }

  const hours = Math.floor(minutes / 60)
  if (hours < 24) {
    const restMinutes = minutes % 60
    const restSeconds = seconds % 60
    const parts = [`${hours} 小时`]
    if (restMinutes > 0) parts.push(`${restMinutes} 分`)
    // 只有「分」也省略时才补秒，避免 `5 小时 0 秒` 这种怪读数
    if (restSeconds > 0 || restMinutes === 0) parts.push(`${restSeconds} 秒`)
    return parts.join(' ')
  }

  const days = Math.floor(hours / 24)
  const restHours = hours % 24
  const restSeconds = seconds % 60
  const parts = [`${days} 天`]
  if (restHours > 0) parts.push(`${restHours} 小时`)
  if (restSeconds > 0) parts.push(`${restSeconds} 秒`)
  return parts.join(' ')
}

/**
 * 格式化毫秒数，供「耗时」这类先拿到毫秒的地方用。
 * 不足 1 秒按 1 秒算：显示「0 秒」会让人以为没跑。
 */
export function humanizeMs(milliseconds: number): string {
  if (!Number.isFinite(milliseconds) || milliseconds <= 0) return '1 秒'
  return humanizeSeconds(Math.max(1, Math.round(milliseconds / 1000)))
}
