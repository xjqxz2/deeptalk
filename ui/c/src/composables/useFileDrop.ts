/**
 * 文件拖拽（把文件拖进对话框让小橘读）。
 *
 * 抽成 composable 是因为会话页和空态首页各有一个输入区，
 * 两处都要能拖。复制两遍很容易改一处漏一处——之前就只在会话页接了拖拽，
 * 首页拖文件毫无反应。
 */
import { onBeforeUnmount, ref } from 'vue'

/** 拖拽状态与事件绑定器。 */
export interface FileDrop {
  /** 是否正在拖拽文件（用来控制遮罩）。 */
  dragging: ReturnType<typeof ref<boolean>>
  /** 绑定到容器上的事件处理器。 */
  handlers: {
    dragenter: (event: DragEvent) => void
    dragover: (event: DragEvent) => void
    dragleave: (event: DragEvent) => void
    drop: (event: DragEvent) => void
  }
}

/** 判断这次拖拽是否带文件（拖动选中的文字不算）。 */
function hasFiles(event: DragEvent): boolean {
  const types = event.dataTransfer?.types
  if (!types) return false
  return Array.from(types).includes('Files')
}

/**
 * 创建一个拖拽接收器。
 * @param onDrop 松手时的回调，参数是文件数组
 */
export function useFileDrop(onDrop: (files: File[]) => void | Promise<void>): FileDrop {
  const dragging = ref(false)
  // dragenter/dragleave 在子元素之间移动时会反复触发，用计数避免遮罩闪烁
  let depth = 0

  function dragenter(event: DragEvent): void {
    if (!hasFiles(event)) return
    event.preventDefault()
    depth += 1
    dragging.value = true
  }

  function dragover(event: DragEvent): void {
    if (!hasFiles(event)) return
    // 不 preventDefault 的话浏览器会直接用文件打开页面，整个会话就丢了
    event.preventDefault()
    if (event.dataTransfer) event.dataTransfer.dropEffect = 'copy'
  }

  function dragleave(event: DragEvent): void {
    // dragleave 不看 dataTransfer：离开时浏览器给的 types 可能是空的，
    // 用 hasFiles 过滤会导致「离开后遮罩不消失」。只在确实在拖的时候才递减。
    if (depth === 0) return
    event.preventDefault()
    depth = Math.max(0, depth - 1)
    if (depth === 0) dragging.value = false
  }

  async function drop(event: DragEvent): Promise<void> {
    if (!hasFiles(event)) return
    event.preventDefault()
    depth = 0
    dragging.value = false
    const files = Array.from(event.dataTransfer?.files ?? [])
    if (!files.length) return
    await onDrop(files)
  }

  // 切路由时若正在拖，遮罩会挂在卸载的组件上，这里兜一下
  onBeforeUnmount(() => {
    depth = 0
    dragging.value = false
  })

  return { dragging, handlers: { dragenter, dragover, dragleave, drop } }
}
