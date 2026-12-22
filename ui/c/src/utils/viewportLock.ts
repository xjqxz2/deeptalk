/**
 * 锁死整页拖拽（PWA / 手机端固定视口）。
 *
 * 为什么 CSS 之外还要这一层：iOS Safari / standalone PWA 里，根容器即使
 * `overflow:hidden` + `overscroll-behavior:none`，在非滚动区域（顶栏、Logo、
 * 输入框卡片）按住拖动仍可能把整个 WebView 橡皮筋回弹。这里在捕获阶段
 * 判断本次触摸是否落在「真正可滚动的容器」或输入控件里：
 * - 是：放行原生滚动，保留列表惯性滚动、输入框选字与光标拖动；
 * - 否：`preventDefault()` 掉 touchmove，页面不会跟着手指位移。
 * 只拦 touchmove，不影响 click / pointer 事件（侧栏滑动手势、按住说话、
 * 按钮点击都照常）。
 */

/** 浏览器会把它们当作用户可滚动的 overflow 值。 */
const SCROLLABLE_OVERFLOW = new Set(['auto', 'scroll', 'overlay'])

/** 输入类控件需要保留原生选字 / 光标拖动。 */
function isEditableTarget(element: Element): boolean {
  return Boolean(element.closest('input, textarea, select, [contenteditable]'))
}

/**
 * 触摸起点到根节点之间是否存在真正可滚动的容器（内容必须超出可视区）。
 * 只声明了 `overflow:auto` 但内容没溢出的容器不算，否则拖空态页仍然会动。
 */
function hasScrollableAncestor(target: EventTarget | null): boolean {
  let element = target instanceof Element ? target : null
  while (element && element !== document.documentElement) {
    if (isEditableTarget(element)) return true
    const style = getComputedStyle(element)
    const canScrollY =
      SCROLLABLE_OVERFLOW.has(style.overflowY) && element.scrollHeight > element.clientHeight + 1
    const canScrollX =
      SCROLLABLE_OVERFLOW.has(style.overflowX) && element.scrollWidth > element.clientWidth + 1
    if (canScrollY || canScrollX) return true
    element = element.parentElement
  }
  return false
}

/** 是否允许本次触摸驱动原生滚动；每次 touchstart 重新判定。 */
let allowNativeScroll = false

/** 安装整页拖拽锁；应在应用挂载后调用一次。 */
export function lockPageDrag(): void {
  if (typeof document === 'undefined') return

  const onTouchStart = (event: TouchEvent): void => {
    allowNativeScroll = hasScrollableAncestor(event.target)
  }

  const onTouchMove = (event: TouchEvent): void => {
    if (!allowNativeScroll && event.cancelable) event.preventDefault()
  }

  // 捕获阶段安装：先于页面内部的手势监听执行；被动监听无法 preventDefault，必须显式 passive:false
  document.addEventListener('touchstart', onTouchStart, { passive: true, capture: true })
  document.addEventListener('touchmove', onTouchMove, { passive: false, capture: true })
}
