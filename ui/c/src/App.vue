<script setup lang="ts">
/** 应用根组件：统一主题与中文语言包，跟随系统深浅色，并上报前台状态。 */
import { onBeforeUnmount, onMounted, ref } from 'vue'
import zhCN from 'ant-design-vue/es/locale/zh_CN'
import { antdTheme, darkAntdTheme, watchColorScheme } from '@config/theme'
import { reportPresence } from '@/services/push'

const dark = ref(false)
const stop = watchColorScheme((value) => {
  dark.value = value
})

/**
 * 上报「是否在前台」，服务端据此决定生成完成时要不要发通知。
 *
 * 切后台必须立刻发出去：手机浏览器会在几秒内挂起页面，
 * 之后页面里的任何代码（包括定时器）都不再执行。
 */
function syncPresence(): void {
  reportPresence(document.visibilityState === 'hidden')
}

/** pagehide 覆盖「直接关掉/切走」这种不会触发 visibilitychange 的情况。 */
function onPageHide(): void {
  reportPresence(true)
}

onMounted(() => {
  document.addEventListener('visibilitychange', syncPresence)
  window.addEventListener('pagehide', onPageHide)
  // 首次进入报告一次前台，避免上次会话残留的「不在前台」标记
  reportPresence(false)
})

onBeforeUnmount(() => {
  stop()
  document.removeEventListener('visibilitychange', syncPresence)
  window.removeEventListener('pagehide', onPageHide)
})
</script>

<template>
  <a-config-provider :theme="dark ? darkAntdTheme : antdTheme" :locale="zhCN">
    <router-view />
  </a-config-provider>
</template>
