import { t as translate } from '../../i18n';
import {
  firewallRuleNames,
  firewallRuleOriginLabel,
  firewallRuleRemarkLabel,
} from './firewallLabels';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  saveFirewallRule,
  deleteFirewallRule,
  batchFirewallRules,
  type FirewallRule,
} from '../../api/security';
import { Button, Select, Space, Tag, Tooltip, Typography } from 'antd';
import { formatTime } from '../../utils/format';
import { countryLabel } from './countries';
import type { FirewallPageState } from './Firewall';
import { useQueryClient } from '@tanstack/react-query';
export default function FirewallRuleTable({
  batchAction,
  expired,
  fixedActions,
  kind,
  listening,
  message,
  modal,
  open,
  query,
  pagination,
  rows,
  selected,
  setBatchAction,
  setDetail,
  setSelected,
  setWorking,
  working,
}: Pick<
  FirewallPageState,
  | 'batchAction'
  | 'expired'
  | 'fixedActions'
  | 'kind'
  | 'listening'
  | 'message'
  | 'modal'
  | 'open'
  | 'query'
  | 'pagination'
  | 'rows'
  | 'selected'
  | 'setBatchAction'
  | 'setDetail'
  | 'setSelected'
  | 'setWorking'
  | 'working'
>) {
  const client = useQueryClient();
  const removeRules = async (ids: string[]) => {
    const keys = { queryKey: ['security-firewall'] };
    await client.cancelQueries(keys);
    client.setQueriesData<typeof query.data>(keys, (data) => {
      if (!data) return data;
      const rules = data.rules.filter((rule) => !ids.includes(rule.id));
      const deleted = data.rules.length - rules.length;
      if (!deleted) return data;
      return {
        ...data,
        rules,
        total: Math.max(0, data.total - deleted),
        counts: {
          ...data.counts,
          [kind]: Math.max(0, (data.counts[kind] ?? 0) - deleted),
        },
      };
    });
    void client.invalidateQueries({ ...keys, refetchType: 'none' });
  };
  const common = [
    {
      title: translate('ui.policy'),
      key: 'policy',
      width: 64,
      render: (_: unknown, row: FirewallRule) =>
        row.readOnly ? (
          <Typography.Text type={row.policy === 'deny' ? 'danger' : 'success'}>
            {row.policy === 'allow'
              ? translate('ui.firewall_allow')
              : translate('ui.reject')}
          </Typography.Text>
        ) : (
          <Tooltip
            title={translate(
              'ui.click_to_switch_to',
              row.policy === 'allow'
                ? translate('ui.reject')
                : translate('ui.firewall_allow'),
            )}
          >
            <Button
              type="link"
              size="small"
              danger={row.policy === 'deny'}
              disabled={working}
              style={{ padding: 0 }}
              onClick={async () => {
                const policy = row.policy === 'allow' ? 'deny' : 'allow';
                setWorking(true);
                try {
                  await saveFirewallRule({ ...row, policy }, row.id);
                  await query.refetch();
                  message.success(
                    translate(
                      'ui.policy_switched_to',
                      policy === 'allow'
                        ? translate('ui.firewall_allow')
                        : translate('ui.reject'),
                    ),
                  );
                } finally {
                  setWorking(false);
                }
              }}
            >
              {row.policy === 'allow'
                ? translate('ui.firewall_allow')
                : translate('ui.reject')}
            </Button>
          </Tooltip>
        ),
    },
    {
      title: translate('ui.direction'),
      dataIndex: 'direction',
      width: 64,
      render: (value: string) =>
        value === 'in'
          ? translate('ui.inbound')
          : value === 'out'
            ? translate('ui.outbound')
            : translate('ui.two_way'),
    },
    {
      title: translate('ui.status_3'),
      key: 'enabled',
      width: 72,
      render: (_: unknown, row: FirewallRule) => (
        <Typography.Text
          type={row.enabled && !expired(row) ? 'success' : 'secondary'}
        >
          {expired(row)
            ? translate('ui.expired_2')
            : row.enabled
              ? translate('ui.enable')
              : translate('ui.disable_3')}
        </Typography.Text>
      ),
    },
  ];
  const columns =
    kind === 'port'
      ? [
          {
            title: translate('ui.agreements'),
            dataIndex: 'protocol',
            width: 76,
            render: (protocol: string) =>
              protocol === 'both' ? 'TCP/UDP' : protocol.toUpperCase(),
          },
          {
            title: translate('ui.port'),
            dataIndex: 'ports',
            width: 136,
            render: (value: string) =>
              value === 'all' ? translate('ui.all_ports') : value,
          },
          {
            title: translate('ui.port_listening'),
            key: 'listen',
            width: 112,
            render: (_: unknown, row: FirewallRule) =>
              query.data?.listenersKnown ? (
                <Space size={4}>
                  {listening(row)?.length
                    ? translate('ui.normal')
                    : translate('ui.unused')}
                  {!!listening(row)?.length && (
                    <Button
                      type="link"
                      size="small"
                      onClick={() => setDetail(row)}
                    >
                      {translate('ui.details_2')}
                    </Button>
                  )}
                </Space>
              ) : (
                translate('ui.unknown')
              ),
          },
          ...common.filter((col) => col.key !== 'enabled'),
          {
            title: translate('ui.source_ip'),
            dataIndex: 'peer',
            width: 224,
            ellipsis: true,
            render: (value: string) =>
              value === 'any' ? (
                translate('ui.all_ips')
              ) : (
                <Tooltip
                  title={
                    <span style={{ whiteSpace: 'pre-line' }}>{value}</span>
                  }
                >
                  {value.split('\n').join('、')}
                </Tooltip>
              ),
          },
        ]
      : kind === 'ip'
        ? [
            {
              title: translate('ui.ip_address_2'),
              dataIndex: 'peer',
              width: 180,
              ellipsis: true,
              render: (value: string) => (
                <Tooltip
                  title={
                    <span style={{ whiteSpace: 'pre-line' }}>{value}</span>
                  }
                >
                  {value.split('\n').join('、')}
                </Tooltip>
              ),
            },
            {
              title: translate('ui.ip_location_2'),
              dataIndex: 'location',
              width: 160,
              render: (value?: string) => value || '—',
            },
            ...common,
          ]
        : kind === 'forward'
          ? [
              {
                title: translate('ui.agreements'),
                dataIndex: 'protocol',
                width: 80,
              },
              {
                title: translate('ui.source_port'),
                dataIndex: 'ports',
                width: 100,
              },
              {
                title: translate('ui.objective_ip'),
                dataIndex: 'targetIP',
                width: 180,
                ellipsis: true,
              },
              {
                title: translate('ui.destination_port'),
                dataIndex: 'targetPort',
                width: 110,
              },
            ]
          : [
              {
                title: translate('ui.region'),
                dataIndex: 'country',
                width: 224,
                render: (value: string) => countryLabel(value),
              },
              {
                title: translate('ui.port'),
                dataIndex: 'ports',
                width: 130,
                render: (value: string) =>
                  !value || value === 'all' ? translate('ui.all_ports') : value,
              },
              ...common.filter((col) => col.dataIndex !== 'direction'),
            ];
  return (
    <>
      <ContentSizedTable<FirewallRule>
        className="security-data-table"
        fillColumn={
          kind === 'port'
            ? rows.some((row) => row.peer !== 'any')
              ? 'peer'
              : 'ports'
            : ['peer', 'targetIP', 'country']
        }
        growColumns={['remark']}
        rowKey="id"
        rowSelection={{
          selectedRowKeys: selected,
          preserveSelectedRowKeys: true,
          onChange: setSelected,
          getCheckboxProps: (row) => ({ disabled: row.readOnly }),
        }}
        loading={query.isLoading}
        dataSource={rows}
        size="middle"
        pagination={{
          ...pagination,
          showSizeChanger: true,
          showTotal: (total) => translate('ui.entries', total),
        }}
        columns={[
          ...columns,
          {
            title: translate('ui.source_of_rules'),
            dataIndex: 'origin',
            render: (_, row) =>
              row.origin && (
                <Tooltip title={row.detail}>
                  <Tag
                    className="firewall-origin"
                    color={row.readOnly ? 'default' : 'processing'}
                  >
                    {firewallRuleOriginLabel(row.origin)}
                  </Tag>
                </Tooltip>
              ),
          },
          {
            title: translate('ui.notes'),
            dataIndex: 'remark',
            width: 260,
            render: (value: string) => firewallRuleRemarkLabel(value),
          },
          {
            title: translate('ui.time_2'),
            dataIndex: 'createdAt',
            width: 170,
            render: (value: string) =>
              value && !value.startsWith('0001-') ? formatTime(value) : '—',
          },
          ...(kind === 'ip'
            ? [
                {
                  title: translate('ui.expiry_time'),
                  dataIndex: 'expiresAt',
                  width: 170,
                  render: (value: string | null) =>
                    value ? formatTime(value) : translate('ui.permanent'),
                },
              ]
            : []),
          {
            title: translate('ui.actions_2'),
            key: 'actions',
            fixed: fixedActions,
            render: (_, row) =>
              row.readOnly ? (
                <Typography.Text type="secondary">
                  {translate('ui.read_only')}
                </Typography.Text>
              ) : (
                <Space size={12}>
                  <Button type="link" size="small" onClick={() => open(row)}>
                    {translate('ui.edit_2')}
                  </Button>
                  <Button
                    type="link"
                    size="small"
                    danger
                    disabled={working}
                    onClick={() =>
                      modal.confirm({
                        title: translate(
                          'ui.delete_7',
                          firewallRuleNames[row.kind],
                        ),
                        content: row.ports || row.peer || row.country,
                        onOk: async () => {
                          await deleteFirewallRule(row.id);
                          await removeRules([row.id]);
                        },
                      })
                    }
                  >
                    {translate('ui.delete_3')}
                  </Button>
                </Space>
              ),
          },
        ]}
      />
      <Space wrap style={{ marginTop: 16 }}>
        <Select
          value={batchAction}
          onChange={setBatchAction}
          style={{ width: 180, maxWidth: '100%' }}
          options={[
            { value: 'delete', label: translate('ui.delete_rule') },
            { value: 'enable', label: translate('ui.enable_rules') },
            { value: 'disable', label: translate('ui.disable_rules') },
          ]}
        />
        <Button
          disabled={!selected.length || working}
          onClick={() =>
            modal.confirm({
              title: translate(
                'ui.check_rule_enforcement',
                selected.length,
                batchAction === 'delete'
                  ? translate('ui.delete_3')
                  : batchAction === 'enable'
                    ? translate('ui.enable')
                    : translate('ui.disable_3'),
              ),
              onOk: async () => {
                setWorking(true);
                try {
                  await batchFirewallRules(selected.map(String), batchAction);
                  if (batchAction === 'delete')
                    await removeRules(selected.map(String));
                  else await query.refetch();
                  setSelected([]);
                  message.success(translate('ui.batch_operation_completed'));
                } finally {
                  setWorking(false);
                }
              },
            })
          }
        >
          {translate('ui.batch_operations')}
        </Button>
      </Space>
    </>
  );
}
