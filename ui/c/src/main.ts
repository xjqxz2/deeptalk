/** C 端应用入口：装配 Pinia、路由与 Ant Design Vue。 */
import { createApp } from 'vue'
import { createPinia } from 'pinia'
import 'ant-design-vue/dist/reset.css'
import '@deeptalk/shared/style.css'
import './styles/global.css'
import App from './App.vue'
import router from './router'
import { registerServiceWorker } from './utils/pwa'
import { lockPageDrag } from './utils/viewportLock'

const app = createApp(App)
app.use(createPinia())
app.use(router)
// antd 组件由 unplugin-vue-components 按需注册，这里不再整包 use(Antd)
app.mount('#app')

// PWA / 手机端：整页固定，滚动只发生在页面内部的滚动容器里
lockPageDrag()

// 只在生产构建注册；开发期不缓存，避免热更新被 Service Worker 拦截
registerServiceWorker()
