import { t as translate } from '../../i18n';
import {
  Alert,
  Collapse,
  Descriptions,
  Flex,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd';
import type {
  Manifest,
  PluginAccessItem,
  PluginAccessPreview,
} from '../../api/plugin';
import { SPACING } from '../../styles/tokens';

const wrap = { overflowWrap: 'anywhere' } as const;
const list = { margin: 0, paddingInlineStart: 20, ...wrap };
const riskRank = { high: 2, attention: 1 };

function compareRisk(first: PluginAccessItem, second: PluginAccessItem) {
  return (
    (second.risk ? riskRank[second.risk] : 0) -
    (first.risk ? riskRank[first.risk] : 0)
  );
}

function RiskTag({ risk }: Pick<PluginAccessItem, 'risk'>) {
  if (!risk) return null;
  return (
    <Tag color={risk === 'high' ? 'error' : 'warning'}>
      {risk === 'high'
        ? translate('ui.high_risk')
        : translate('ui.medium_risk')}
    </Tag>
  );
}

export default function PluginAccessReview({
  manifest,
  preview,
  startCollapsed,
  onTogglePermission,
  togglingPermission,
}: {
  manifest: Manifest;
  preview: PluginAccessPreview;
  startCollapsed: boolean;
  onTogglePermission?: (code: string, enabled: boolean) => void | Promise<void>;
  togglingPermission?: string;
}) {
  const permissions = [...preview.permissions].sort(compareRisk);
  const enabledCount = permissions.filter(
    (item) => item.enabled !== false,
  ).length;
  const risks = [
    ...preview.runtimeRisks,
    ...permissions.filter((item) => item.risk),
  ].sort(compareRisk);
  const hasHighRisk = risks[0]?.risk === 'high';
  return (
    <Flex
      vertical
      gap={SPACING.lg}
      style={{ marginBlock: SPACING.lg, ...wrap }}
    >
      <Descriptions
        size="small"
        column={1}
        items={[
          {
            key: 'name',
            label: translate('ui.plugin'),
            children: `${manifest.name} / ${manifest.id}`,
          },
          {
            key: 'version',
            label: translate('ui.version_author'),
            children: (
              <>
                {manifest.version} /{' '}
                {manifest.homepage &&
                /^https?:\/\//i.test(manifest.homepage) ? (
                  <a
                    href={manifest.homepage}
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    {manifest.author || manifest.homepage}
                  </a>
                ) : (
                  manifest.author || translate('ui.not_provided')
                )}
              </>
            ),
          },
          {
            key: 'ui',
            label: translate('ui.frontend'),
            children:
              manifest.uiMode === 'legacy'
                ? translate('ui.native_embedded')
                : translate('ui.separate_pages'),
          },
          {
            key: 'sandbox',
            label: translate('ui.backend'),
            children: manifest.sandbox
              ? translate(
                  'ui.independent_sandbox_cpu_memory_mib_number_of_tasks',
                  manifest.sandbox.cpuPercent || 100,
                  manifest.sandbox.memoryMiB || 256,
                  manifest.sandbox.maxProcesses || 64,
                  manifest.sandbox.network === 'outbound'
                    ? translate('ui.allow_outstation_network')
                    : translate('ui.only_the_return_ring'),
                )
              : manifest.type === 'process'
                ? translate('ui.compatibility_process')
                : translate('ui.static_plugins'),
          },
        ]}
      />
      {risks.length > 0 ||
      manifest.execAllow?.length ||
      manifest.fsRoots?.length ? (
        <Alert
          type={hasHighRisk ? 'error' : 'warning'}
          showIcon
          message={translate('ui.please_check_these_risk_lines')}
          description={
            <Flex vertical gap={SPACING.sm}>
              <ul style={list}>
                {risks.map((item) => (
                  <li key={item.label} style={{ marginBlock: SPACING.xs }}>
                    <RiskTag risk={item.risk} />
                    <Typography.Text strong>{item.label}</Typography.Text>{' '}
                    {item.scope}
                  </li>
                ))}
              </ul>
              {!!manifest.execAllow?.length && (
                <div>
                  <Typography.Text strong>
                    {translate('ui.white_list_of_commands')}
                  </Typography.Text>{' '}
                  {manifest.execAllow.map((command) => (
                    <Typography.Text key={command} code style={wrap}>
                      {command}
                    </Typography.Text>
                  ))}
                </div>
              )}
              {!!manifest.fsRoots?.length && (
                <div>
                  <Typography.Text strong>
                    {translate('ui.file_accessories')}
                  </Typography.Text>{' '}
                  {manifest.fsRoots.map((root) => (
                    <Typography.Text key={root} code style={wrap}>
                      {root}
                    </Typography.Text>
                  ))}
                </div>
              )}
            </Flex>
          }
        />
      ) : null}
      <Collapse
        size="small"
        defaultActiveKey={startCollapsed ? [] : ['permissions', 'capabilities']}
        items={[
          {
            key: 'permissions',
            label: onTogglePermission
              ? translate(
                  'ui.host_permissions_opened',
                  enabledCount,
                  permissions.length,
                )
              : translate('ui.host_permissions', permissions.length),
            children: (
              <Flex vertical gap={SPACING.sm}>
                {onTogglePermission && permissions.length > 0 && (
                  <Typography.Text type="secondary">
                    {translate(
                      'ui.default_closes_when_high_risk_privileges_are_installed',
                    )}
                  </Typography.Text>
                )}
                {permissions.map((item) => {
                  const enabled = item.enabled !== false;
                  return (
                    <Flex
                      key={item.code}
                      justify="space-between"
                      align="flex-start"
                      gap={SPACING.md}
                    >
                      <div style={{ flex: 1, minWidth: 0 }}>
                        <Space wrap size={SPACING.xs}>
                          <Typography.Text strong>{item.label}</Typography.Text>
                          <Typography.Text code>{item.code}</Typography.Text>
                          <RiskTag risk={item.risk} />
                          {onTogglePermission && !enabled && (
                            <Tag>{translate('ui.closed')}</Tag>
                          )}
                        </Space>
                        {(onTogglePermission || !item.risk) && (
                          <div>
                            <Typography.Text type="secondary">
                              {item.scope}
                            </Typography.Text>
                          </div>
                        )}
                      </div>
                      {onTogglePermission && (
                        <Switch
                          size="small"
                          checked={enabled}
                          loading={togglingPermission === item.code}
                          disabled={
                            !!togglingPermission &&
                            togglingPermission !== item.code
                          }
                          aria-label={translate(
                            'ui.switches',
                            item.label,
                            item.code,
                          )}
                          onChange={(checked) =>
                            void onTogglePermission(item.code, checked)
                          }
                        />
                      )}
                    </Flex>
                  );
                })}
                {manifest.type === 'process' ? (
                  <Typography.Text type="secondary">
                    {translate(
                      'ui.process_plugins_can_also_read_your_own_information',
                    )}
                  </Typography.Text>
                ) : permissions.length === 0 ? (
                  <Typography.Text type="secondary">
                    {translate('ui.not_declared_host_permissions')}
                  </Typography.Text>
                ) : null}
              </Flex>
            ),
          },
          {
            key: 'capabilities',
            label: translate(
              'ui.panel_extension_capability',
              preview.capabilities.length,
            ),
            children: preview.capabilities.length ? (
              <Descriptions
                column={1}
                size="small"
                items={preview.capabilities.map((item) => ({
                  key: item.label,
                  label: item.label,
                  children: item.items.join('、'),
                }))}
              />
            ) : (
              <Typography.Text type="secondary">
                {translate('ui.undeclared_panel_extension')}
              </Typography.Text>
            ),
          },
        ]}
      />
      <Typography.Text type="secondary">
        {translate('ui.the_list_is_generated_by_plugin_declaration_and')}
      </Typography.Text>
    </Flex>
  );
}
