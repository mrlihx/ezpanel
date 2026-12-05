import { t as translate } from '../../i18n';
import { firewallRuleNames, firewallRuleOrigins } from './firewallLabels';
import { lazy, Suspense, useState } from 'react';
import {
  Alert,
  Skeleton,
  App,
  Button,
  Card,
  Divider,
  Form,
  Input,
  Select,
  Space,
  Switch,
  Tabs,
  Tooltip,
  Typography,
  Grid,
} from 'antd';
import { RotateCw } from 'lucide-react';
import { useQuery } from '@tanstack/react-query';
import dayjs from 'dayjs';
import {
  firewall,
  saveFirewall,
  updateFirewallIPPools,
  type FirewallRule,
} from '../../api/security';
import { countryOptions } from './countries';
import { saveBlob } from '../../utils/download';
function download(name: string, content: string) {
  saveBlob(content, name, 'application/json');
}
const FirewallRuleTable = lazy(() => import('./FirewallRuleTable'));
const FirewallRuleEditor = lazy(() => import('./FirewallRuleEditor'));
const FirewallRuleImport = lazy(() => import('./FirewallRuleImport'));
const FirewallPortDetail = lazy(() => import('./FirewallPortDetail'));
function useFirewall() {
  const fixedActions = Grid.useBreakpoint().lg ? ('right' as const) : undefined;
  const { message, modal } = App.useApp();
  const [kind, setKind] = useState<FirewallRule['kind']>('port');
  const [keyword, setKeyword] = useState('');
  const [listenStatus, setListenStatus] = useState('');
  const [policy, setPolicy] = useState<FirewallRule['policy'] | ''>('');
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const query = useQuery({
    queryKey: [
      'security-firewall',
      kind,
      keyword,
      page,
      size,
      listenStatus,
      policy,
    ],
    queryFn: ({ signal }) => {
      const params = new URLSearchParams({
        kind,
        keyword,
        page: String(page),
        page_size: String(size),
      });
      if (kind === 'port') {
        if (listenStatus) params.set('listen', listenStatus);
        if (policy) params.set('policy', policy);
      }
      const search = keyword.toLowerCase().trim();
      if (search) {
        if (kind === 'region') {
          for (const item of countryOptions) {
            if (item.label.toLowerCase().includes(search))
              params.append('country', item.value);
          }
        }
        for (const [origin, label] of [
          ...Object.entries(firewallRuleOrigins),
          ['database:', translate('ui.database_remote_access')],
        ]) {
          if (label.toLowerCase().includes(search))
            params.append('origin', origin);
        }
      }
      return firewall(params, signal);
    },
  });
  const pagination = {
    current: page,
    pageSize: size,
    total: query.data?.total,
    onChange(next: number, nextSize: number) {
      setPage(nextSize === size ? next : 1);
      setSize(nextSize);
    },
  };
  const [selected, setSelected] = useState<React.Key[]>([]);
  const [batchAction, setBatchAction] = useState('delete');
  const [editing, setEditing] = useState<FirewallRule | 'new'>();
  const [working, setWorking] = useState(false);
  const [importing, setImporting] = useState(false);
  const [json, setJSON] = useState('');
  const [detail, setDetail] = useState<FirewallRule>();
  const [form] = Form.useForm();
  const peerMode = Form.useWatch('peerMode', form);
  const portMode = Form.useWatch('portMode', form);
  const [updatingPool, setUpdatingPool] = useState(false);
  const config = query.data?.config;
  const refresh = () => void query.refetch();
  const change = async (
    values: Partial<{
      enabled: boolean;
      blockPing: boolean;
      scanProtection: boolean;
    }>,
  ) => {
    if (!config) return;
    setWorking(true);
    try {
      await saveFirewall({ ...config, ...values });
      await query.refetch();
      message.success(translate('ui.settings_saved'));
    } finally {
      setWorking(false);
    }
  };
  const open = (row: FirewallRule | 'new') => {
    setEditing(row);
    form.resetFields();
    form.setFieldsValue(
      row === 'new'
        ? {
            enabled: true,
            protocol: 'tcp',
            policy: kind === 'port' ? 'allow' : 'deny',
            direction: kind === 'region' ? 'both' : 'in',
            peerMode: kind === 'ip' ? 'specified' : 'all',
            peer: '',
            countries: [],
            portMode: 'all',
            targetPort: 80,
          }
        : {
            ...row,
            peerMode: row.peer === 'any' ? 'all' : 'specified',
            peer: row.peer === 'any' ? '' : row.peer,
            countries: row.country.split(',').filter(Boolean),
            portMode: !row.ports || row.ports === 'all' ? 'all' : 'specified',
            ports: !row.ports || row.ports === 'all' ? '' : row.ports,
            expiresAt: row.expiresAt ? dayjs(row.expiresAt) : null,
          },
    );
  };
  const counts = query.data?.counts ?? {};
  const rows = query.data?.rules ?? [];
  const expired = (row: FirewallRule) =>
    !!row.expiresAt && Date.parse(row.expiresAt) <= Date.now();
  const listening = (row: FirewallRule) =>
    query.data?.listeners.filter(
      (listener) =>
        (row.protocol === 'both' || listener.protocol === row.protocol) &&
        (row.ports === 'all' ||
          row.ports.split(',').some((part) => {
            const [a, b] = part.split('-').map(Number);
            return listener.port >= a && listener.port <= (b ?? a);
          })),
    );

  return {
    batchAction,
    change,
    config,
    detail,
    counts,
    editing,
    expired,
    fixedActions,
    form,
    importing,
    json,
    kind,
    listening,
    listenStatus,
    message,
    policy,
    modal,
    open,
    peerMode,
    portMode,
    pagination,
    query,
    refresh,
    rows,
    selected,
    setBatchAction,
    setDetail,
    setEditing,
    setImporting,
    setJSON,
    setKeyword,
    setListenStatus,
    setPolicy,
    setPage,
    setKind,
    setSelected,
    setUpdatingPool,
    setWorking,
    updatingPool,
    working,
  };
}
export type FirewallPageState = ReturnType<typeof useFirewall>;
export default function Firewall() {
  const {
    batchAction,
    change,
    config,
    detail,
    counts,
    editing,
    expired,
    fixedActions,
    form,
    importing,
    json,
    kind,
    listening,
    listenStatus,
    message,
    policy,
    modal,
    open,
    peerMode,
    portMode,
    pagination,
    query,
    refresh,
    rows,
    selected,
    setBatchAction,
    setDetail,
    setEditing,
    setImporting,
    setJSON,
    setKeyword,
    setListenStatus,
    setPolicy,
    setPage,
    setKind,
    setSelected,
    setUpdatingPool,
    setWorking,
    updatingPool,
    working,
  } = useFirewall();
  return (
    <Card className="security-table">
      {query.error && (
        <Alert
          type="error"
          message={query.error.message}
          action={<Button onClick={refresh}>{translate('ui.retry')}</Button>}
        />
      )}
      {query.data && !query.data.available && (
        <Alert
          type="warning"
          message={translate(
            'ui.no_nftables_have_been_installed_please_install_nftables',
          )}
        />
      )}
      {!!query.data?.externalFirewalls.length && (
        <Alert
          type="info"
          message={translate(
            'ui.detected_other_rules_are_being_managed_only_panel',
            query.data.externalFirewalls.join('、'),
          )}
        />
      )}
      <div className="security-toolbar security-status-strip">
        <Space>
          {translate('ui.firewall_switch')}
          <Switch
            checked={query.data?.active ?? false}
            disabled={!query.data?.available}
            loading={working}
            onChange={(enabled) =>
              modal.confirm({
                title: enabled
                  ? translate('ui.activate_system_firewalls')
                  : translate('ui.shut_down_the_system_firewall'),
                content: enabled
                  ? translate(
                      'ui.after_enabled_stop_entry_is_rejected_by_default',
                    )
                  : translate(
                      'ui.the_rules_governing_the_closure_of_panels_and',
                    ),
                onOk: () => change({ enabled }),
              })
            }
          />
        </Space>
        <Divider type="vertical" />
        <Space>
          {translate('ui.banping')}
          <Switch
            checked={config?.blockPing ?? false}
            loading={working}
            disabled={!config}
            onChange={(blockPing) => void change({ blockPing })}
          />
        </Space>
        <Divider type="vertical" />
        <Tooltip title={translate('ui.reread_rules_and_operational_status')}>
          <Button onClick={refresh} loading={query.isFetching}>
            {translate('ui.clear_cache')}
          </Button>
        </Tooltip>
        <Tooltip title={translate('ui.refresh_2')}>
          <Button
            style={{ marginLeft: 'auto' }}
            icon={<RotateCw size={16} strokeWidth={1.9} />}
            aria-label={translate('ui.refresh_the_firewall')}
            loading={query.isFetching}
            onClick={refresh}
          />
        </Tooltip>
      </div>
      <Typography.Paragraph type="secondary">
        {translate('ui.manage_port_ssh')}
        {query.data?.sshPorts.join('、') ?? '—'}
        {translate('ui.pane')} {query.data?.panelPort ?? '—'}
        {translate(
          'ui.the_current_management_ip_will_automatically_release_these',
        )}
      </Typography.Paragraph>
      <Divider />
      <Tabs
        type="card"
        activeKey={kind}
        onChange={(key) => {
          setKind(key as FirewallRule['kind']);
          setPage(1);
          setSelected([]);
          setKeyword('');
          setListenStatus('');
          setPolicy('');
        }}
        items={(Object.keys(firewallRuleNames) as FirewallRule['kind'][]).map(
          (key) => ({
            key,
            label: translate(
              'ui.rule_count',
              firewallRuleNames[key],
              counts[key] ?? 0,
            ),
          }),
        )}
      />
      <div className="security-toolbar">
        <Button
          type="primary"
          disabled={!query.data?.available}
          onClick={() => open('new')}
        >
          {translate('ui.add_2')}
          {firewallRuleNames[kind]}
        </Button>
        <Button
          onClick={() => {
            setJSON('');
            setImporting(true);
          }}
        >
          {translate('ui.import_rules')}
        </Button>
        <Button
          onClick={async () => {
            const { config } = await firewall();
            download(
              'firewall-' + kind + '.json',
              JSON.stringify(
                config.rules.filter((row) => row.kind === kind),
                null,
                2,
              ),
            );
          }}
        >
          {translate('ui.export_rules')}
        </Button>
        {kind === 'region' && (
          <Button
            loading={updatingPool}
            disabled={!config}
            onClick={async () => {
              setUpdatingPool(true);
              try {
                const result = await updateFirewallIPPools();
                await query.refetch();
                message.success(
                  result.count
                    ? translate(
                        'ui.updated_ip_ranges_for_countries_and_regions',
                        result.count,
                      )
                    : translate('ui.no_region_rules_need_updating'),
                );
              } finally {
                setUpdatingPool(false);
              }
            }}
          >
            {translate('ui.update_ip_pool')}
          </Button>
        )}
        {kind === 'port' && (
          <Button
            disabled={!config}
            onClick={() => {
              let scanProtection = config?.scanProtection ?? false;
              modal.confirm({
                title: translate('ui.portproof_scan'),
                content: (
                  <>
                    <Typography.Paragraph>
                      {translate(
                        'ui.filtering_irregular_tcp_scans_such_as_null_xmas',
                      )}
                    </Typography.Paragraph>
                    <Switch
                      defaultChecked={config?.scanProtection}
                      onChange={(value) => {
                        scanProtection = value;
                      }}
                    />
                  </>
                ),
                onOk: () =>
                  change({
                    scanProtection,
                  }),
              });
            }}
          >
            {translate('ui.portproof_scan')}
          </Button>
        )}
        <div className="security-rule-search">
          {kind === 'port' && (
            <>
              <Select
                aria-label={translate('ui.firewall_listen_status')}
                prefix={translate('ui.firewall_listen_status')}
                value={listenStatus}
                options={[
                  { value: '', label: translate('ui.all_2') },
                  {
                    value: 'listening',
                    label: translate('ui.normal'),
                  },
                  {
                    value: 'unused',
                    label: translate('ui.unused'),
                  },
                  { value: 'unknown', label: translate('ui.unknown') },
                ]}
                onChange={(value) => {
                  setListenStatus(value);
                  setPage(1);
                  setSelected([]);
                }}
              />
              <Select
                aria-label={translate('ui.policy')}
                prefix={translate('ui.policy')}
                value={policy}
                options={[
                  { value: '', label: translate('ui.all_2') },
                  { value: 'allow', label: translate('ui.firewall_allow') },
                  { value: 'deny', label: translate('ui.reject') },
                ]}
                onChange={(value) => {
                  setPolicy(value);
                  setPage(1);
                  setSelected([]);
                }}
              />
            </>
          )}
          <Input.Search
            className="security-search"
            key={kind}
            placeholder={
              kind === 'ip'
                ? translate('ui.please_enter_an_ip_address_note')
                : kind === 'region'
                  ? translate('ui.please_enter_country_code_note')
                  : kind === 'port'
                    ? translate('ui.search_port_source_or_comment')
                    : translate('ui.search_port_target_ip_or_comment')
            }
            allowClear
            onSearch={(value) => {
              setKeyword(value);
              setPage(1);
              setSelected([]);
            }}
          />
        </div>
      </div>
      {kind === 'region' && (
        <Alert
          type="info"
          style={{ marginBottom: 16 }}
          message={translate(
            'ui.the_regional_rules_use_the_national_territorial_cidr',
          )}
        />
      )}
      <Suspense fallback={<Skeleton active />}>
        <FirewallRuleTable
          batchAction={batchAction}
          expired={expired}
          fixedActions={fixedActions}
          kind={kind}
          listening={listening}
          message={message}
          modal={modal}
          open={open}
          query={query}
          pagination={pagination}
          rows={rows}
          selected={selected}
          setBatchAction={setBatchAction}
          setDetail={setDetail}
          setSelected={setSelected}
          setWorking={setWorking}
          working={working}
        />
      </Suspense>
      {!!editing && (
        <Suspense fallback={null}>
          <FirewallRuleEditor
            editing={editing}
            form={form}
            kind={kind}
            message={message}
            peerMode={peerMode}
            portMode={portMode}
            query={query}
            setEditing={setEditing}
            setWorking={setWorking}
            working={working}
          />
        </Suspense>
      )}
      {importing && (
        <Suspense fallback={null}>
          <FirewallRuleImport
            importing={importing}
            json={json}
            kind={kind}
            message={message}
            query={query}
            setImporting={setImporting}
            setJSON={setJSON}
            setWorking={setWorking}
            working={working}
          />
        </Suspense>
      )}
      {!!detail && (
        <Suspense fallback={null}>
          <FirewallPortDetail
            detail={detail}
            listening={listening}
            setDetail={setDetail}
          />
        </Suspense>
      )}
    </Card>
  );
}
