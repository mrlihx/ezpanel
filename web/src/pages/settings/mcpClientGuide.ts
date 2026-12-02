export const MCP_CLIENTS = {
  codex: [
    'Codex',
    '确认配置作用域和实际 CODEX_HOME，将 TOML 合并到生效的 config.toml（用户级默认 ~/.codex/config.toml）。',
  ],
  workbuddy: [
    'WorkBuddy',
    '在「连接器 → 自定义连接器 → 配置 MCP」中添加 EzPanel，选择 Streamable HTTP 并配置 Authorization 请求头。有配置编辑入口时，合并下方 JSON。',
  ],
  cursor: [
    'Cursor',
    '在 MCP 设置中打开生效的 mcp.json，按用户级或工作区作用域合并 EzPanel 条目。',
  ],
  vscode: [
    'VS Code / GitHub Copilot',
    '打开用户的 MCP 配置，或按需使用 .vscode/mcp.json，将 EzPanel 条目合并到 servers。',
  ],
  gemini_cli: [
    'Gemini CLI',
    '在生效的 settings.json 中合并 mcpServers 条目。用户级默认 ~/.gemini/settings.json，项目级为 .gemini/settings.json。',
  ],
  antigravity: [
    'Google Antigravity',
    '从当前客户端的 MCP 设置打开生效的 mcp_config.json，将 EzPanel 条目合并到 mcpServers。',
  ],
  claude: [
    'Claude（Code / Desktop）',
    '确认当前使用的是 Claude Code 还是 Desktop，并从下方两段配置中选择对应的一段。',
  ],
  generic: [
    '通用 Streamable HTTP',
    '识别客户端和生效的配置范围，按该客户端的语法填写连接参数。以下 JSON 是通用示例。',
  ],
} as const;

export type McpClientKind = keyof typeof MCP_CLIENTS;

export function buildMcpClientGuide(
  client: McpClientKind,
  endpoint: string,
  token: string,
): string {
  const [label, setup] = MCP_CLIENTS[client];
  const authorization = `Bearer ${token || '<YOUR_MCP_TOKEN>'}`;
  const headers = { Authorization: authorization };
  const http = { type: 'http', url: endpoint, headers };
  let config: string;

  if (client === 'codex') {
    const toml = [
      '[mcp_servers.ezpanel]',
      `url = ${JSON.stringify(endpoint)}`,
      `http_headers = { Authorization = ${JSON.stringify(authorization)} }`,
    ].join('\n');
    config = `\`\`\`toml\n${toml}\n\`\`\``;
  } else {
    const servers = {
      workbuddy: { ...http, type: 'streamableHttp' },
      cursor: { url: endpoint, headers },
      vscode: http,
      gemini_cli: { httpUrl: endpoint, headers },
      antigravity: { serverUrl: endpoint, headers },
      claude: http,
      generic: http,
    };
    const rootKey = client === 'vscode' ? 'servers' : 'mcpServers';
    config = `\`\`\`json\n${JSON.stringify({ [rootKey]: { ezpanel: servers[client] } }, null, 2)}\n\`\`\``;
    if (client === 'claude') {
      const desktop = {
        mcpServers: {
          ezpanel: {
            command: 'npx',
            args: [
              '-y',
              'mcp-remote',
              endpoint,
              '--header',
              'Authorization:${EZPANEL_MCP_AUTH}',
            ],
            env: { EZPANEL_MCP_AUTH: authorization },
          },
        },
      };
      config = `### Claude Code\n\n合并到当前作用域的 MCP 配置。含密钥的配置使用用户级或项目私有作用域。\n\n${config}\n\n### Claude Desktop\n\n在开发者设置中打开 claude_desktop_config.json。经用户同意后使用 Node.js 的 mcp-remote 桥接远程 HTTP，再重启客户端。\n\n\`\`\`json\n${JSON.stringify(desktop, null, 2)}\n\`\`\``;
    }
  }

  return [
    '# EzPanel MCP 接入配置提示词',
    '',
    token
      ? '可将本文交给你信任的 AI Agent。本文包含完整密钥，请妥善保存。'
      : '本文使用密钥占位符。请在面板选择有效凭据后再接入。',
    '',
    '## 给 AI Agent 的配置任务',
    '',
    `请为 ${label} 接入 EzPanel MCP，并验证连接及工具发现。${setup}`,
    '',
    '1. 确认客户端可访问接入地址，支持 Streamable HTTP 和 Bearer 鉴权。',
    '2. 备份现有配置，仅合并 ezpanel 条目，保留其他 MCP 服务和客户端设置。如有同名条目，确认属于同一面板再更新。',
    '3. 保留接入地址和密钥原值，不修改面板启停状态或凭据权限。不要把密钥写入命令行历史、日志、回复或 Git。',
    '4. HTTPS 保持证书校验，私有 CA 由用户提供。HTTP 仅用于可信网络。',
    '5. 重新加载客户端，通过 MCP 初始化和 tools/list 验证接入，不执行 tools/call。若需重启或开启新会话，请明确告知。',
    '6. 报告配置位置、连接结果和工具发现结果，隐藏密钥。',
    '',
    '## 连接配置',
    '',
    config,
    '',
    '服务停止或凭据停用、删除、过期后，客户端将无法调用面板工具。',
    ...(endpoint.startsWith('http:')
      ? ['', '当前地址使用 HTTP。跨不可信网络使用前，请先配置 HTTPS。']
      : []),
    '',
  ].join('\n');
}
