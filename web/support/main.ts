import { createApp, h } from 'vue'
import AppShell from '../shared/AppShell.vue'
import '../shared/style.css'

createApp({ render: () => h(AppShell, { workspace: 'support' }) }).mount('#app')
