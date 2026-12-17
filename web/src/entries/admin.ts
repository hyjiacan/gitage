import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import 'element-plus/dist/index.css'
import '@/styles/base.css'
import '@/styles/admin.css'
import AppAdmin from '@/AppAdmin.vue'
import router, { installUnauthorizedHandler } from '@/router/admin'

const app = createApp(AppAdmin)
const pinia = createPinia()
app.use(pinia)
app.use(ElementPlus, { locale: zhCn })
app.use(router)
installUnauthorizedHandler()
app.mount('#app')
