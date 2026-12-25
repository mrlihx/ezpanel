import DefaultTheme from 'vitepress/theme'
import { useRoute } from 'vitepress'
import { h, watch } from 'vue'
import Landing from './Landing.vue'
import './site.css'

export default {
  extends: DefaultTheme,
  Layout: {
    setup() {
      const route = useRoute()
      watch([() => route.path, () => route.hash], () => {
        // 通过主题原有的折叠按钮更新状态，保留键盘交互和 aria-expanded。
        const expanded = document.querySelectorAll(
          '#VPSidebarNav .level-1.collapsible:not(.has-active) > .item > button[aria-expanded="true"]',
        )
        for (const button of expanded) button.click()
      }, { flush: 'post' })
      return () => h(DefaultTheme.Layout)
    },
  },
  enhanceApp({ app }) {
    app.component('Landing', Landing)
  },
}
