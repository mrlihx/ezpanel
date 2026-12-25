<script setup>
import { computed, ref, shallowRef, watch } from 'vue'
import { useData, withBase } from 'vitepress'

const { lang } = useData()
const english = computed(() => lang.value === 'en')
const screenshotFiles = import.meta.glob('../../../screenshots/*/*.webp', {
  eager: true,
  query: '?url',
  import: 'default',
})

const panels = [
  { image: 'dashboard', page: 'monitoring', zh: ['服务器概览', '查看系统负载、资源用量、网络趋势和服务器信息。'], en: ['Server overview', 'See system load, resource usage, network trends, and server details.'] },
  { image: 'websites', page: 'websites', zh: ['网站管理', '部署网站和反向代理，配置域名、证书和运行环境。'], en: ['Websites', 'Deploy websites and reverse proxies, then configure domains, certificates, and runtimes.'] },
  { image: 'databases', page: 'databases', zh: ['数据库', '按引擎管理实例、账号、备份和导入。'], en: ['Databases', 'Manage instances, accounts, backups, and imports by database engine.'] },
  { image: 'docker-app-store', page: 'docker', zh: ['Docker 应用', '从应用目录部署服务，或导入已有 Compose 项目。'], en: ['Docker apps', 'Deploy services from the catalog or import an existing Compose project.'] },
  { image: 'multi-node', page: 'nodes', zh: ['多机管理', '集中查看节点状态、互传文件，编排 MySQL 和 Redis 主从复制。'], en: ['Multi-node', 'Check node status, transfer files, and set up MySQL and Redis replication.'] },
  { image: 'waf', page: 'monitoring#网站防护与-waf', zh: ['WAF 防护', '查看规则命中和拦截记录，按站点配置防护。'], en: ['WAF', 'Review rule matches and blocked requests, and configure protection per site.'], englishPage: 'monitoring#website-protection-and-waf' },
  { image: 'site-monitoring', page: 'monitoring#网站监控', zh: ['网站监控', '通过请求趋势、响应时间和请求日志定位网站问题。'], en: ['Website traffic', 'Trace site issues using request trends, response times, and logs.'], englishPage: 'monitoring#website-monitoring' },
  { image: 'system-monitor', page: 'monitoring#系统历史监控', zh: ['系统监控', '按时间查看 CPU、内存、负载和磁盘或网络 I/O。'], en: ['System monitoring', 'Review CPU, memory, load, disk, and network I/O over time.'], englishPage: 'monitoring#system-monitoring-history' },
]
const active = shallowRef(panels[1])
const installCommand = 'curl -fsSL https://raw.githubusercontent.com/mrlihx/ezpanel/main/scripts/install.sh -o ezpanel-install.sh && sudo bash ezpanel-install.sh'
const copyState = ref('')
watch(english, () => { copyState.value = '' })

function guide(page = '') {
  const [name, heading] = page.split('#')
  const destination = name ? `${name}.html` : ''
  return withBase(`/${english.value ? 'en/' : ''}guide/${destination}${heading ? `#${heading}` : ''}`)
}

function screenshot(name) {
  return screenshotFiles[`../../../screenshots/${english.value ? 'en' : 'zh-CN'}/${name}.webp`]
}

function panelText(panel) {
  return english.value ? panel.en : panel.zh
}

async function copyInstall() {
  try {
    await navigator.clipboard.writeText(installCommand)
    copyState.value = english.value ? 'Copied' : '已复制'
  } catch {
    copyState.value = english.value ? 'Select the command to copy it' : '请选中命令手动复制'
  }
}
</script>

<template>
  <main class="ez-landing">
    <div class="ez-wrap">
      <section class="ez-hero" aria-labelledby="ez-title">
        <div>
          <h1 id="ez-title">
            <span>{{ english ? 'Your Linux server' : 'Linux 服务器' }}</span>{{ ' ' }}
            <span>{{ english ? 'control panel' : '运维面板' }}</span>
          </h1>
          <p class="ez-intro">
            {{ english ? 'Manage websites, databases, Docker services, and multiple servers from one self-hosted panel.' : '在自己的服务器上部署 EzPanel，集中管理网站、数据库、Docker 服务和多个节点。' }}
          </p>
          <div class="ez-actions">
            <a class="ez-primary" :href="guide('install')">{{ english ? 'Install EzPanel' : '安装 EzPanel' }} <span aria-hidden="true">↗</span></a>
            <a class="ez-secondary" :href="guide()">{{ english ? 'Read the guide' : '查看使用手册' }} <span aria-hidden="true">→</span></a>
          </div>
        </div>
        <div class="ez-hero-image">
          <img :src="screenshot('dashboard')" :alt="english ? 'EzPanel dashboard with server metrics and a network chart' : 'EzPanel 概览，显示服务器资源和网络流量'" width="1560" height="990" fetchpriority="high">
        </div>
      </section>

      <section class="ez-explore" aria-labelledby="ez-explore-title">
        <div class="ez-section-heading">
          <h2 id="ez-explore-title">{{ english ? 'Explore the panel' : '浏览面板功能' }}</h2>
          <p>{{ english ? 'Select a module to see its interface and open the guide.' : '选择一个模块，查看对应界面和操作说明。' }}</p>
        </div>
        <div class="ez-gallery">
          <div class="ez-preview">
            <img :key="active.image" :src="screenshot(active.image)" :alt="panelText(active)[0]" width="1560" height="990" loading="lazy">
            <div class="ez-caption">
              <p aria-live="polite">{{ panelText(active)[1] }}</p>
              <a :href="guide(english && active.englishPage ? active.englishPage : active.page)">{{ english ? 'Open guide' : '查看说明' }} <span aria-hidden="true">→</span></a>
            </div>
          </div>
          <div class="ez-panel-list" role="group" :aria-label="english ? 'Panel modules' : '面板模块'">
            <button v-for="panel in panels" :key="panel.image" type="button" :aria-pressed="active === panel" @click="active = panel">
              <img :src="screenshot(panel.image)" alt="" width="88" height="56" loading="lazy">
              <span>{{ panelText(panel)[0] }}</span>
              <span class="ez-panel-arrow" aria-hidden="true">→</span>
            </button>
          </div>
        </div>
      </section>

      <section class="ez-install" aria-labelledby="ez-install-title">
        <div>
          <h2 id="ez-install-title">{{ english ? 'Install on your server' : '在服务器上安装' }}</h2>
          <p>{{ english ? 'Run in an interactive terminal on Ubuntu 22.04+ or Debian 12+ (amd64 or arm64).' : '在 Ubuntu 22.04+ 或 Debian 12+（amd64 或 arm64）的交互终端运行。' }}</p>
          <a :href="guide('install')">{{ english ? 'Installation and first sign-in' : '安装与首次登录' }} <span aria-hidden="true">→</span></a>
        </div>
        <div class="ez-command">
          <code>{{ installCommand }}</code>
          <button type="button" @click="copyInstall">{{ english ? 'Copy' : '复制' }}</button>
          <span class="ez-copy-status" role="status">{{ copyState }}</span>
        </div>
      </section>
      <footer class="ez-footer">
        <span>EzPanel</span>
        <a href="https://github.com/mrlihx/ezpanel">GitHub ↗</a>
        <a href="https://github.com/mrlihx/ezpanel/releases">{{ english ? 'Releases' : '版本发布' }} ↗</a>
        <a href="https://github.com/mrlihx/ezpanel/issues">{{ english ? 'Report an issue' : '反馈问题' }} ↗</a>
      </footer>
    </div>
  </main>
</template>
