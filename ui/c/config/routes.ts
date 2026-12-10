/**
 * C 端路由表：路由、标题与页面级权限的唯一数据源。
 * 说明：会话页与空态共用 ChatLayout，保证切换会话时侧栏不重建。
 */
import type { RouteRecordRaw } from 'vue-router'

/** 应用路由。 */
export const appRoutes: RouteRecordRaw[] = [
  {
    path: '/',
    component: () => import('@/layouts/ChatLayout.vue'),
    children: [
      {
        path: '',
        name: 'chat-empty',
        component: () => import('@/pages/chat/ChatEmptyPage.vue'),
        meta: { title: '新对话', requiresAuth: true },
      },
      {
        path: 'chat/:id',
        name: 'chat-session',
        component: () => import('@/pages/chat/ChatSessionPage.vue'),
        meta: { title: '对话', requiresAuth: true },
      },
      {
        // 个人 MCP 与 Skill：挂在 ChatLayout 下，保留侧栏便于回到对话
        // 个人 MCP 与个人 Skill 分成两个入口，各自直达对应 Tab
        path: 'personal/mcp',
        name: 'personal-mcp',
        component: () => import('@/pages/personal/PersonalPage.vue'),
        meta: { title: 'MCP 管理', requiresAuth: true },
      },
      {
        path: 'personal/skills',
        name: 'personal-skills',
        component: () => import('@/pages/personal/PersonalPage.vue'),
        meta: { title: 'Skill 管理', requiresAuth: true },
      },
      {
        // 旧地址兜底：/personal 跳到 MCP 管理
        path: 'personal',
        redirect: { name: 'personal-mcp' },
      },
      {
        // 定时任务管理：任务由小橘在对话里创建，这里只做查看 / 停止 / 删除
        path: 'tasks',
        name: 'tasks',
        component: () => import('@/pages/tasks/TasksPage.vue'),
        meta: { title: '定时任务管理', requiresAuth: true },
      },
      {
        // 「小橘对你的了解」：从对话里自动提炼的长期记忆，可纠正与删除
        path: 'memory',
        name: 'memory',
        component: () => import('@/pages/memory/MemoryPage.vue'),
        meta: { title: '小橘对你的了解', requiresAuth: true },
      },
      {
        // 存储管理：看小橘在对话里用 user_store 记住了什么，可查看明文与删除
        path: 'store',
        name: 'store',
        component: () => import('@/pages/store/StorePage.vue'),
        meta: { title: '存储管理', requiresAuth: true },
      },
    ],
  },
  {
    path: '/s/:token',
    name: 'share',
    component: () => import('@/pages/share/SharePage.vue'),
    meta: { title: '分享的对话', public: true },
  },
  {
    path: '/login',
    name: 'login',
    component: () => import('@/pages/auth/LoginPage.vue'),
    meta: { title: '登录', public: true, layout: 'auth' },
  },
  {
    path: '/register',
    name: 'register',
    component: () => import('@/pages/auth/RegisterPage.vue'),
    meta: { title: '注册', public: true, layout: 'auth' },
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'not-found',
    component: () => import('@/pages/NotFoundPage.vue'),
    meta: { title: '页面不存在', public: true },
  },
]
