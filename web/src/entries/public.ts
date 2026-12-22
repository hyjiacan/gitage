import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import 'element-plus/dist/index.css'
import 'element-plus/theme-chalk/dark/css-vars.css'
import '@/styles/base.css'
import '@/styles/hljs.css'
import '@/styles/markdown.css'
import AppPublic from '@/AppPublic.vue'
import router from '@/router/public'
import { initTheme } from '@/utils/theme'

initTheme()

const app = createApp(AppPublic)
app.use(createPinia())
app.use(ElementPlus, { locale: zhCn })
app.use(router)
app.mount('#app')
