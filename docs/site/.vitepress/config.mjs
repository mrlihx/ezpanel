import { copyFile } from 'node:fs/promises'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitepress'
import { slug } from 'github-slugger'
import { chineseSidebar, englishSidebar, references } from './sidebar.mjs'

const repository = 'https://github.com/mrlihx/ezpanel'
const base = process.env.VITEPRESS_BASE || '/ezpanel/'
const referenceFiles = new Set(references.flatMap((page) => [`${page}.md`, `${page}.en.md`]))

export default defineConfig({
  title: 'EzPanel',
  base,
  srcDir: '..',
  vite: {
    publicDir: 'site/public',
    // 上一级的参考文档也使用官网工程内的 Vue 依赖。
    resolve: {
      alias: [
        { find: /^vue$/, replacement: fileURLToPath(import.meta.resolve('vue/dist/vue.runtime.esm-bundler.js')) },
        { find: 'vue/server-renderer', replacement: fileURLToPath(import.meta.resolve('vue/server-renderer')) },
      ],
    },
  },
  head: [['link', { rel: 'icon', href: `${base}ezpanel-icon.png` }]],
  rewrites: {
    'site/:page*': ':page*',
    ...Object.fromEntries(references.map((page) => [`${page}.en.md`, `en/${page}.md`])),
  },
  locales: {
    root: {
      label: '简体中文',
      lang: 'zh-CN',
      description: 'EzPanel 官网与使用手册。管理 Linux 服务器上的网站、数据库、Docker 和多个节点。',
      themeConfig: {
        nav: [
          { text: '首页', link: '/' },
          { text: '使用手册', link: '/guide/', activeMatch: '^/guide/' },
          { text: '版本发布', link: `${repository}/releases` },
        ],
        sidebar: chineseSidebar,
        outline: { label: '本页内容' },
        docFooter: { prev: '上一页', next: '下一页' },
        returnToTopLabel: '返回顶部',
        sidebarMenuLabel: '章节',
        darkModeSwitchLabel: '外观',
        langMenuLabel: '语言',
      },
    },
    en: {
      label: 'English',
      lang: 'en',
      description: 'EzPanel website and user guide for managing Linux servers, websites, databases, Docker, and multiple nodes.',
      themeConfig: {
        nav: [
          { text: 'Home', link: '/en/' },
          { text: 'User guide', link: '/en/guide/', activeMatch: '^/en/guide/' },
          { text: 'Releases', link: `${repository}/releases` },
        ],
        sidebar: englishSidebar,
      },
    },
  },
  themeConfig: {
    logo: '/ezpanel-icon.png',
    socialLinks: [{ icon: 'github', link: repository }],
    search: {
      provider: 'local',
      options: {
        locales: {
          root: {
            translations: {
              button: { buttonText: '搜索文档', buttonAriaLabel: '搜索文档' },
              modal: {
                noResultsText: '没有找到相关内容',
                resetButtonTitle: '清除搜索',
                footer: { selectText: '选择', navigateText: '切换', closeText: '关闭' },
              },
            },
          },
        },
      },
    },
  },
  markdown: {
    anchor: { slugify: slug },
    config(markdown) {
      // GitHub 文档仍用原始文件名，官网在渲染时换成对应的发布路径。
      markdown.core.ruler.before('linkify', 'published-document-links', (state) => {
        const source = basename(state.env.path ?? '')
        for (const block of state.tokens) {
          for (const token of block.children ?? []) {
            if (token.type !== 'link_open') continue
            const href = token.attrGet('href')
            const relativeReference = href.replace(/^(?:\.{1,2}\/)+/, '')
            const [referenceFile] = relativeReference.split('#', 1)
            if (referenceFiles.has(referenceFile)) {
              token.attrSet('href', referenceFile.endsWith('.en.md')
                ? `/en/${relativeReference.replace('.en.md', '.md')}`
                : `/${relativeReference}`)
            } else if (href.startsWith('../') && referenceFiles.has(source)) {
              const target = href.slice(3)
              const branchView = target.endsWith('/') ? 'tree' : 'blob'
              token.attrSet('href', `${repository}/${branchView}/main/${target}`)
            } else if (/^openapi(?:\.en)?\.yaml$/.test(href)) {
              token.attrSet('href', `/${href}`)
            }
          }
        }
      })
    },
  },
  async buildEnd(site) {
    await Promise.all(['openapi.yaml', 'openapi.en.yaml'].map((file) =>
      copyFile(resolve(site.srcDir, file), resolve(site.outDir, file)),
    ))
  },
})
