import { t as translate } from '../../i18n';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import LogText from '../../components/LogText';
import { useState } from 'react';
import { Link } from 'react-router-dom';
import ApplicationInstallGuide from '../../components/ApplicationInstallGuide';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Empty,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Row,
  Select,
  Skeleton,
  Space,
  Statistic,
  Switch,
  Tag,
  Typography,
} from 'antd';
import { request } from '../../api/client';
import { databaseInstances } from '../../api/software';
import ContentSizedTable from '../../components/ContentSizedTable';

const root = '/api/software/protection';
const queryKey = ['fail2ban-protection'];
const ports = { sshd: 22, ftpd: 21, mysql: 3306 };
const names = { sshd: 'sshd', ftpd: 'ftpd（Pure-FTPd）', mysql: 'mysql' };
type Service = keyof typeof ports;
type Rule = {
  service: Service;
  enabled: boolean;
  maxRetry: number;
  findTime: number;
  banTime: number;
  port: number;
  logPath?: string;
};
type IPList = 'blacklist' | 'whitelist';
type Protection = {
  installed: boolean;
  running: boolean;
  rules: Partial<Record<Service, Rule>>;
  blacklist: string[];
  whitelist: string[];
};

function useProtection() {
  const client = useQueryClient();
  const query = useQuery({
    queryKey,
    queryFn: () => request<Protection>(root, { silentError: true }),
  });
  const mutation = useMutation({
    mutationFn: (action: () => Promise<unknown>) => action(),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey });
      void client.invalidateQueries({ queryKey: ['software-catalog'] });
    },
  });
  return { query, mutation };
}

const saveRule = (rule: Rule) =>
  request(root + '/rules/' + rule.service, { method: 'PUT', data: rule });

function defaults(service: Service, port = ports[service]): Rule {
  return {
    service,
    enabled: true,
    maxRetry: 5,
    findTime: 300,
    banTime: 86400,
    port,
  };
}

export function Fail2banRules() {
  const { query, mutation } = useProtection();
  const { message } = App.useApp();
  const [editing, setEditing] = useState<Rule | 'new'>();
  const [logs, setLogs] = useState<Service>();
  if (query.isPending) return <Skeleton active />;
  if (query.error) return <Alert type="error" message={query.error.message} />;
  const { installed, running, rules } = query.data;
  if (!installed)
    return (
      <ApplicationInstallGuide
        name="Fail2ban"
        install="fail2ban"
        onDetect={() => void query.refetch()}
      />
    );
  const services = Object.keys(ports) as Service[];
  const rows = services.flatMap((service) => {
    const rule = rules[service];
    return rule?.maxRetry ? [rule] : [];
  });
  const available = services.filter((service) => !rules[service]?.maxRetry);
  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      {!running && (
        <Alert
          type="info"
          showIcon
          message={translate('ui.fail2ban_service_stopped')}
        />
      )}
      <Button
        type="primary"
        disabled={!available.length}
        onClick={() => setEditing('new')}
      >
        {translate('ui.create_rules')}
      </Button>
      <ContentSizedTable<Rule>
        rowKey="service"
        fillColumn="service"
        dataSource={rows}
        size="small"
        pagination={false}
        columns={[
          {
            title: translate('ui.protection_services'),
            dataIndex: 'service',
            render: (service: Service) => names[service],
          },
          {
            title: translate('ui.status_3'),
            render: (_, rule) => (
              <Tag color={rule.enabled && running ? 'success' : 'default'}>
                {rule.enabled
                  ? running
                    ? translate('ui.enabled_2')
                    : translate('ui.service_stopped')
                  : translate('ui.disabled_2')}
              </Tag>
            ),
          },
          {
            title: translate('ui.maximum_number_of_retries'),
            dataIndex: 'maxRetry',
          },
          { title: translate('ui.port'), dataIndex: 'port' },
          { title: translate('ui.period_seconds'), dataIndex: 'findTime' },
          { title: translate('ui.ban_time_sec'), dataIndex: 'banTime' },
          {
            title: translate('ui.actions_2'),
            key: 'actions',
            render: (_, rule) => (
              <Space wrap>
                <Button
                  type="link"
                  size="small"
                  onClick={() => setEditing(rule)}
                >
                  {translate('ui.edit_2')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  onClick={() => setLogs(rule.service)}
                >
                  {translate('ui.logs')}
                </Button>
                <Popconfirm
                  title={
                    translate('ui.delete_4') +
                    names[rule.service] +
                    translate('ui.protection_rules')
                  }
                  onConfirm={async () => {
                    await mutation.mutateAsync(() =>
                      request(root + '/rules/' + rule.service, {
                        method: 'DELETE',
                      }),
                    );
                    message.success(translate('ui.rule_deleted'));
                  }}
                >
                  <Button
                    type="link"
                    size="small"
                    danger
                    loading={mutation.isPending}
                  >
                    {translate('ui.delete_3')}
                  </Button>
                </Popconfirm>
              </Space>
            ),
          },
        ]}
      />
      {editing && (
        <RuleModal
          rule={editing === 'new' ? defaults(available[0]) : editing}
          options={editing === 'new' ? available : undefined}
          onClose={() => setEditing(undefined)}
          onSave={async (rule) => {
            await mutation.mutateAsync(() => saveRule(rule));
            setEditing(undefined);
            message.success(translate('ui.rules_saved'));
          }}
          saving={mutation.isPending}
        />
      )}
      {logs && <RuleLogs service={logs} onClose={() => setLogs(undefined)} />}
    </Space>
  );
}

export function Fail2banIPList({ list }: { list: IPList }) {
  const { query, mutation } = useProtection();
  const { message } = App.useApp();
  const [draft, setDraft] = useState<string>();
  if (query.isPending) return <Skeleton active />;
  if (query.error) return <Alert type="error" message={query.error.message} />;
  const saved = query.data[list].join('\n');
  return (
    <Space
      direction="vertical"
      size="middle"
      style={{ width: '100%', maxWidth: 550 }}
    >
      <Input.TextArea
        aria-label={
          list === 'blacklist'
            ? translate('ui.ip_blacklist')
            : translate('ui.ip_white_list')
        }
        rows={10}
        value={draft ?? saved}
        placeholder={'192.0.2.1\n192.0.2.0/24\n2001:db8::/32'}
        onChange={(event) => setDraft(event.target.value)}
      />
      <Typography.Text type="secondary">
        {list === 'blacklist'
          ? translate('ui.enter_one_ipv4_ipv6_or_web_section_in')
          : translate('ui.each_line_is_filled_with_an_ipv4_ipv6')}
      </Typography.Text>
      <Button
        type="primary"
        disabled={
          !query.data.installed || draft === undefined || draft === saved
        }
        loading={mutation.isPending}
        onClick={async () => {
          await mutation.mutateAsync(() =>
            request(root + '/ips/' + list, {
              method: 'PUT',
              data: { addresses: draft },
            }),
          );
          setDraft(undefined);
          message.success(translate('ui.list_saved'));
        }}
      >
        {translate('ui.save_2')}
      </Button>
    </Space>
  );
}

export function SSHProtection({ port }: { port: number }) {
  const { query, mutation } = useProtection();
  const { message } = App.useApp();
  const [editing, setEditing] = useState(false);
  const [logs, setLogs] = useState(false);
  const configured = query.data?.rules.sshd;
  const rule = configured?.maxRetry
    ? { ...configured, port }
    : defaults('sshd', port);
  const enabled = Boolean(query.data?.running && configured?.enabled);
  async function save(values: Rule) {
    await mutation.mutateAsync(() => saveRule(values));
    setEditing(false);
    message.success(translate('ui.ssh_security_is_preserved'));
  }
  return (
    <Card
      title={translate('ui.ssh_safety')}
      size="small"
      loading={query.isPending}
    >
      {query.error ? (
        <Alert type="error" message={query.error.message} />
      ) : query.data?.installed ? (
        <Space wrap size="middle">
          <Switch
            aria-label={translate('ui.ssh_safety')}
            checked={enabled}
            loading={mutation.isPending}
            onChange={(checked) => void save({ ...rule, enabled: checked })}
          />
          <Button onClick={() => setEditing(true)}>
            {translate('ui.configuration')}
          </Button>
          <Button onClick={() => setLogs(true)}>{translate('ui.logs')}</Button>
        </Space>
      ) : (
        <Link to="/apps?install=fail2ban">
          {translate('ui.install_fail2ban')}
        </Link>
      )}
      {editing && (
        <RuleModal
          rule={{ ...rule, enabled: configured?.enabled ?? false }}
          ssh
          onClose={() => setEditing(false)}
          onSave={save}
          saving={mutation.isPending}
        />
      )}
      {logs && <RuleLogs service="sshd" onClose={() => setLogs(false)} />}
    </Card>
  );
}

function RuleModal({
  rule,
  options,
  ssh,
  onClose,
  onSave,
  saving,
}: {
  rule: Rule;
  options?: Service[];
  ssh?: boolean;
  onClose: () => void;
  onSave: (rule: Rule) => Promise<void>;
  saving: boolean;
}) {
  const [form] = Form.useForm<Rule>();
  const service = Form.useWatch('service', form) ?? rule.service;
  const mysqlInstances = useQuery({
    queryKey: ['database-instances', 'mysql'],
    queryFn: ({ signal }) => databaseInstances('mysql', signal),
    enabled: service === 'mysql',
  });
  return (
    <Modal
      open
      title={
        ssh
          ? translate('ui.ssh_security_configuration')
          : options
            ? translate('ui.create_protection_rules')
            : translate('ui.modification_of_the_rules_of_protection')
      }
      onCancel={onClose}
      onOk={() => form.submit()}
      confirmLoading={saving}
      okText={translate('ui.save_2')}
      cancelText={translate('ui.cancel_2')}
    >
      <ApplicationSettingsForm<Rule>
        form={form}

        initialValues={rule}
        onFinish={(v) => void onSave({ ...rule, ...v })}
      >
        {!ssh && (
          <>
            <Form.Item
              name="service"
              label={translate('ui.protection_services')}
            >
              <Select<Service>
                disabled={!options}
                options={(options ?? [service]).map((value) => ({
                  value,
                  label: names[value],
                }))}
                onChange={(value) => form.setFieldValue('port', ports[value])}
              />
            </Form.Item>
            <Form.Item
              name="enabled"
              label={translate('ui.enable_protection_2')}
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
            <Form.Item
              name="port"
              label={translate('ui.port')}
              rules={[{ required: true }]}
            >
              <InputNumber
                min={1}
                max={65535}
                precision={0}
                style={{ width: '100%' }}
              />
            </Form.Item>
          </>
        )}
        <Form.Item
          name="maxRetry"
          label={translate('ui.maximum_number_of_retries')}
          rules={[{ required: true }]}
        >
          <InputNumber
            min={1}
            max={999}
            precision={0}
            style={{ width: '100%' }}
          />
        </Form.Item>
        <Form.Item
          name="findTime"
          label={translate('ui.cycle')}
          rules={[{ required: true }]}
        >
          <InputNumber
            min={1}
            precision={0}
            addonAfter={translate('ui.sec_3')}
            style={{ width: '100%' }}
          />
        </Form.Item>
        <Form.Item
          name="banTime"
          label={translate('ui.prohibited_time')}
          rules={[{ required: true }]}
        >
          <InputNumber
            min={1}
            precision={0}
            addonAfter={translate('ui.sec_3')}
            style={{ width: '100%' }}
          />
        </Form.Item>
        {service === 'mysql' && !!mysqlInstances.data?.list.length && (
          <Form.Item label={translate('ui.mysql_instance')}>
            <Select
              placeholder={translate(
                'ui.select_instance_bring_port_and_log_path',
              )}
              options={mysqlInstances.data.list.map((item) => ({
                value: item.id,
                label: item.name + ' · ' + item.port,
              }))}
              onChange={(id) => {
                const instance = mysqlInstances.data!.list.find(
                  (item) => item.id === id,
                )!;
                form.setFieldsValue({
                  port: instance.port,
                  logPath:
                    instance.errorLogPath ??
                    `/opt/ezpanel/log/mysql/${instance.id}/error.log`,
                });
              }}
            />
          </Form.Item>
        )}
        {service === 'mysql' && (
          <Form.Item
            name="logPath"
            label={translate('ui.authentication_failed_log')}
            extra={translate('ui.fills_in_the_readable_mysql_error_log_path')}
          >
            <Input placeholder="/var/log/mysql/error.log" />
          </Form.Item>
        )}
      </ApplicationSettingsForm>
    </Modal>
  );
}

type RuleLogView = {
  log: string;
  ips: string[] | null;
  stats?: {
    totalBanned: number;
    totalFailed: number;
    currentlyBanned: number;
    currentlyFailed: number;
  };
};

function RuleLogs({
  service,
  onClose,
}: {
  service: Service;
  onClose: () => void;
}) {
  const { message } = App.useApp();
  const url = root + '/rules/' + service;
  const logs = useQuery({
    queryKey: ['fail2ban-logs', service],
    queryFn: () => request<RuleLogView>(url + '/logs', { silentError: true }),
  });
  const unban = useMutation({
    mutationFn: (ip: string) =>
      request(url + '/unban', { method: 'POST', data: { ip } }),
    onSuccess: async () => {
      await logs.refetch();
      message.success(translate('ui.band'));
    },
  });
  if (service === 'sshd') {
    const stats = logs.data?.stats;
    return (
      <Modal
        open
        title={translate('ui.blast_log')}
        onCancel={onClose}
        width={760}
        footer={
          <Button loading={logs.isFetching} onClick={() => void logs.refetch()}>
            {translate('ui.refresh_2')}
          </Button>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {logs.error && <Alert type="error" message={logs.error.message} />}
          {logs.isPending ? (
            <Skeleton active />
          ) : (
            logs.data && (
              <>
                <Card size="small">
                  <Row gutter={[16, 16]} justify="center">
                    {[
                      {
                        title: translate('ui.total_number_of_blockades'),
                        value: stats?.totalBanned,
                      },
                      {
                        title: translate(
                          'ui.total_number_of_connections_failed',
                        ),
                        value: stats?.totalFailed,
                      },
                      {
                        title: translate('ui.current_number_of_blocked_ips'),
                        value: stats?.currentlyBanned,
                      },
                      {
                        title: translate('ui.current_number_of_failed_ips'),
                        value: stats?.currentlyFailed,
                      },
                    ].map(({ title, value }) => (
                      <Col
                        key={title}
                        xs={12}
                        sm={6}
                        style={{ textAlign: 'center' }}
                      >
                        <Statistic title={title} value={value ?? '—'} />
                      </Col>
                    ))}
                  </Row>
                </Card>
                <ContentSizedTable<{ ip: string }>
                  rowKey="ip"
                  fillColumn="ip"
                  size="small"
                  dataSource={(logs.data.ips ?? []).map((ip) => ({ ip }))}
                  pagination={false}
                  scroll={{ y: 320 }}
                  locale={{
                    emptyText: stats
                      ? translate('ui.no_currently_blocked_ip')
                      : translate(
                          'ui.currently_no_ssh_protection_statistics_available',
                        ),
                  }}
                  columns={[
                    { title: 'IP', dataIndex: 'ip' },
                    {
                      title: translate('ui.actions_2'),
                      key: 'action',
                      align: 'right',
                      render: (_, { ip }) => (
                        <Popconfirm
                          title={
                            translate('ui.disarm_2') +
                            ip +
                            translate('ui.the_blockade')
                          }
                          onConfirm={() => unban.mutateAsync(ip)}
                        >
                          <Button
                            type="link"
                            size="small"
                            disabled={unban.isPending}
                          >
                            {translate('ui.unblock_2')}
                          </Button>
                        </Popconfirm>
                      ),
                    },
                  ]}
                />
              </>
            )
          )}
        </Space>
      </Modal>
    );
  }

  return (
    <Modal
      open
      title={names[service] + translate('ui.protect_log')}
      footer={null}
      onCancel={onClose}
      width={760}
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Button loading={logs.isFetching} onClick={() => void logs.refetch()}>
          {translate('ui.refresh_2')}
        </Button>
        {logs.error && <Alert type="error" message={logs.error.message} />}
        {!!logs.data?.ips?.length && (
          <Space wrap>
            <Typography.Text strong>
              {translate('ui.current_ban')}
            </Typography.Text>
            {logs.data.ips.map((ip) => (
              <Popconfirm
                key={ip}
                title={translate('ui.disarm_2') + ip + translate('ui.the_ban')}
                onConfirm={() => unban.mutateAsync(ip)}
              >
                <Button size="small" disabled={unban.isPending}>
                  {ip}
                  {translate('ui.disarm')}
                </Button>
              </Popconfirm>
            ))}
          </Space>
        )}
        {logs.isPending ? (
          <Skeleton active />
        ) : logs.data?.log ? (
          <LogText
            style={{
              margin: 0,
              maxHeight: '50vh',
              overflow: 'auto',
              whiteSpace: 'pre-wrap',
              overflowWrap: 'anywhere',
            }}
          >
            {logs.data.log}
          </LogText>
        ) : (
          !logs.error && (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description={translate('ui.no_protection_log_for_now')}
            />
          )
        )}
      </Space>
    </Modal>
  );
}
