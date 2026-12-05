import { t as translate } from '../../i18n';
export const MCP_CLIENTS = {
  codex: [
    'Codex',
    translate('ui.confirms_the_configuration_of_the_role_field_and'),
  ],
  workbuddy: [
    'WorkBuddy',
    translate(
      'ui.under_connectors_custom_connectors_configure_mcp_add_ezpanel',
    ),
  ],
  cursor: ['Cursor', translate('ui.opens_the_mcp_json_in_the_mcp_settings')],
  vscode: [
    'VS Code / GitHub Copilot',
    translate('ui.opens_the_user_s_mcp_configuration_or_uses'),
  ],
  gemini_cli: [
    'Gemini CLI',
    translate('ui.merges_mcpservers_entries_in_effective_settlings_json_user'),
  ],
  antigravity: [
    'Google Antigravity',
    translate('ui.opens_an_active_mcp_config_json_from_the'),
  ],
  claude: [
    'Claude（Code / Desktop）',
    translate('ui.confirms_whether_claude_code_is_currently_used_or'),
  ],
  generic: [
    translate('ui.generic'),
    translate('ui.identifys_the_client_and_the_configuration_to_take'),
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
      config = translate(
        'ui.claude_code_merges_into_the_mcp_configuration_of',
        config,
        JSON.stringify(desktop, null, 2),
      );
    }
  }

  return [
    translate('ui.ezpanel_mcp_setup_instructions'),
    '',
    token
      ? translate('ui.share_these_instructions_only_with_an_ai_agent')
      : translate('ui.these_instructions_use_a_key_placeholder_select_a'),
    '',
    translate('ui.setup_task_for_the_ai_agent'),
    '',
    translate(
      'ui.connect_to_ezpanel_mcp_then_verify_connectivity_and',
      label,
      setup,
    ),
    '',
    translate('ui.1_confirm_that_the_client_can_reach_the'),
    translate('ui.2_back_up_the_configuration_merge_only_the'),
    translate('ui.3_keep_the_endpoint_and_key_unchanged_leave'),
    translate('ui.4_keep_https_certificate_verification_enabled_obtain_any'),
    translate('ui.5_reload_the_client_and_verify_mcp_initialization'),
    translate('ui.6_report_the_configuration_path_connection_result_and'),
    '',
    translate('ui.connection_settings'),
    '',
    config,
    '',
    translate('ui.tool_calls_stop_working_when_the_service_stops'),
    ...(endpoint.startsWith('http:')
      ? [
          '',
          translate('ui.this_endpoint_uses_http_configure_https_before_using'),
        ]
      : []),
    '',
  ].join('\n');
}
