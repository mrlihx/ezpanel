import { bi, t as translate } from '../../i18n';
import { useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Empty,
  Input,
  Menu,
  Pagination,
  Segmented,
  Select,
  Tabs,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import { RotateCw } from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useSearchParams } from 'react-router-dom';
import ContentSizedTable from '../../components/ContentSizedTable';
import { request } from '../../api/client';
import { listCrons } from '../../api/cron';
import {
  applicationLog,
  applicationLogTargets,
  applicationSources,
  downloadLogFile,
  runtimeLog,
  saveLogFile,
  sshLogs,
  type SSHEntry,
  type TextLog,
} from '../../api/oplog';
import { catalog } from '../../api/software';
import { useIsAdmin } from '../../stores/auth';
import { formatTime } from '../../utils/format';
import { LogOutput } from './shared';

export function RuntimeLogs() {
  const { modal } = App.useApp();
  const isAdmin = useIsAdmin();
  const [keyword, setKeyword] = useState('');
  const query = useQuery({
    queryKey: ['panel-runtime-log'],
    queryFn: runtimeLog,
  });
  return (
    <div className="logs-runtime">
      <div className="logs-toolbar">
        <div className="logs-controls">
          <Button
            onClick={() => void query.refetch()}
            loading={query.isFetching}
          >
            {translate('ui.refresh_logs')}
          </Button>
          {isAdmin && (
            <Button
              onClick={() =>
                modal.confirm({
                  title: translate('ui.empty_panel_running_logs'),
                  content: translate(
                    'ui.emptys_the_current_and_previous_running_logs_and',
                  ),
                  okButtonProps: { danger: true },
                  onOk: async () => {
                    await request('/api/logs/runtime', { method: 'DELETE' });
                    void query.refetch();
                  },
                })
              }
            >
              {translate('ui.clear_logs')}
            </Button>
          )}
        </div>
        <Input.Search
          className="logs-search"
          placeholder={translate('ui.please_enter_a_search_keyword')}
          allowClear
          onSearch={setKeyword}
        />
      </div>
      <LogOutput
        fill
        data={query.data}
        loading={query.isFetching}
        error={query.error}
        keyword={keyword}
      />
    </div>
  );
}

type CronLogView = {
  name: string;
  path: string;
  size: number;
  log: string;
  truncated: boolean;
  running: boolean;
  cursor: string;
  append?: boolean;
};

export function CronLogs() {
  const { modal } = App.useApp();
  const isAdmin = useIsAdmin();
  const client = useQueryClient();
  const [keyword, setKeyword] = useState(''),
    [logKeyword, setLogKeyword] = useState(''),
    [period, setPeriod] = useState('1'),
    [page, setPage] = useState(1);
  const [selected, setSelected] = useState<string>();
  const crons = useQuery({
    queryKey: ['log-crons', page, keyword],
    queryFn: () => listCrons(page, 20, keyword),
  });
  const job = selected ?? crons.data?.list[0]?.id;
  const params =
    period === 'raw' ? { days: '0', view: 'raw' } : { days: period };
  const text = useQuery({
    queryKey: ['log-cron-view', job, period],
    queryFn: async ({ queryKey, signal }) => {
      const previous = client.getQueryData<CronLogView>(queryKey);
      const next = await request<CronLogView>(`/api/crons/${job}/log-view`, {
        params: { ...params, cursor: previous?.cursor },
        signal,
      });
      return previous && next.append
        ? { ...next, log: previous.log + next.log }
        : next;
    },
    enabled: !!job,
  });
  const logData: TextLog | undefined = text.data
    ? {
        path: text.data.path,
        size: text.data.size,
        content: text.data.log,
        truncated: text.data.truncated,
        clearable: true,
      }
    : undefined;
  return (
    <div className="logs-split">
      <aside className="logs-sidebar">
        <Input.Search
          placeholder={translate('ui.please_enter_a_log_name')}
          allowClear
          onSearch={(value) => {
            setKeyword(value);
            setPage(1);
            setSelected(undefined);
          }}
        />
        {crons.error && <Alert type="error" message={crons.error.message} />}
        <Menu
          selectedKeys={job ? [job] : []}
          items={crons.data?.list.map((row) => ({
            key: row.id,
            label: row.name,
          }))}
          onClick={({ key }) => {
            setSelected(key);
            setLogKeyword('');
          }}
        />
        <Pagination
          size="small"
          simple
          current={page}
          pageSize={20}
          total={crons.data?.total || 0}
          onChange={(value) => {
            setPage(value);
            setSelected(undefined);
          }}
        />
      </aside>
      <section>
        <div className="logs-toolbar">
          <div className="logs-controls">
            <Segmented
              value={period}
              options={[
                { value: '1', label: bi('近 1 天', '1d') },
                { value: '3', label: bi('近 3 天', '3d') },
                { value: '7', label: bi('近 7 天', '7d') },
                { value: '30', label: bi('近 30 天', '30d') },
                { value: 'raw', label: bi('原始日志', 'Raw') },
              ]}
              onChange={(value) => setPeriod(String(value))}
            />
            {text.data?.running && (
              <Tag color="processing">{bi('执行中', 'Running')}</Tag>
            )}
            {isAdmin && (
              <Button
                disabled={!job}
                onClick={() =>
                  modal.confirm({
                    title: translate(
                      'ui.clean_up_the_log_of_this_planned_task',
                    ),
                    content: translate(
                      'ui.clearing_of_closed_implementation_records_and_logs_and',
                    ),
                    okButtonProps: { danger: true },
                    onOk: async () => {
                      await request(`/api/crons/${job}/logs`, {
                        method: 'DELETE',
                      });
                      client.removeQueries({
                        queryKey: ['log-cron-view', job],
                      });
                      void text.refetch();
                    },
                  })
                }
              >
                {translate('ui.clear_log')}
              </Button>
            )}
          </div>
          <div className="logs-controls">
            <Input.Search
              key={job}
              className="logs-search"
              placeholder={translate('ui.please_enter_a_search_keyword')}
              allowClear
              onSearch={setLogKeyword}
            />
            <Button
              icon={<RotateCw size={16} strokeWidth={1.9} />}
              aria-label={translate('ui.refresh_the_planned_task_log')}
              disabled={!job}
              loading={text.isFetching}
              onClick={() => void text.refetch()}
            />
          </div>
        </div>
        {!job ? (
          <Empty description={translate('ui.select_the_log_to_view')} />
        ) : logData && !logData.content && !text.isFetching ? (
          <Empty description={translate('ui.no_execution_log_yet')} />
        ) : (
          <LogOutput
            data={logData}
            loading={text.isFetching}
            error={text.error}
            keyword={logKeyword}
          />
        )}
      </section>
    </div>
  );
}

export function SSHLogs({
  initialStatus = 'all',
  tableClassName,
}: {
  initialStatus?: string;
  tableClassName?: string;
}) {
  const [status, setStatus] = useState(initialStatus),
    [keyword, setKeyword] = useState(''),
    [page, setPage] = useState(1),
    [size, setSize] = useState(20);
  const params = { status, keyword, page, page_size: size };
  const query = useQuery({
    queryKey: ['ssh-login-logs', params],
    queryFn: ({ signal }) => sshLogs(params, signal),
  });

  return (
    <>
      <div className="logs-toolbar">
        <Button onClick={() => void query.refetch()} loading={query.isFetching}>
          {translate('ui.refresh_list')}
        </Button>
        <div className="logs-controls">
          <Segmented
            value={status}
            options={[
              { value: 'all', label: translate('ui.all_2') },
              { value: 'true', label: translate('ui.login_successful') },
              { value: 'false', label: translate('ui.sign_in_failed') },
            ]}
            onChange={(value) => {
              setStatus(String(value));
              setPage(1);
            }}
          />
          <Input.Search
            className="logs-search"
            placeholder={translate('ui.please_enter_an_ip_user_name_for_login')}
            allowClear
            onSearch={(value) => {
              setKeyword(value);
              setPage(1);
            }}
          />
        </div>
      </div>
      {query.error && <Alert type="error" message={query.error.message} />}
      {query.data && (
        <Typography.Paragraph type="secondary">
          {query.data.scope}
          {query.data.truncated ? translate('ui.access_to_read_limit') : ''}
          {translate('ui.displays_when_the_internet_ip_is_not_configured')}
        </Typography.Paragraph>
      )}
      <ContentSizedTable<SSHEntry>
        className={tableClassName}
        fillColumn="address"
        rowKey="id"
        size="middle"
        dataSource={query.data?.list}
        loading={query.isLoading}
        pagination={{
          current: page,
          pageSize: size,
          total: query.data?.total,
          showSizeChanger: true,
          showTotal: (total) => translate('ui.entries', total),
          onChange: (p, s) => {
            setPage(s === size ? p : 1);
            setSize(s);
          },
        }}
        columns={[
          {
            title: translate('ui.ip_address_port'),
            dataIndex: 'address',
            width: 240,
          },
          {
            title: translate('ui.place_of_origin'),
            dataIndex: 'location',
            width: 130,
            render: (location: string) => (
              <span className="ssh-log-location">{location}</span>
            ),
          },
          {
            title: translate('ui.user'),
            dataIndex: 'username',
            ellipsis: true,
          },
          {
            title: translate('ui.status_3'),
            dataIndex: 'success',
            width: 130,
            render: (value) => (
              <Typography.Text type={value ? 'success' : 'danger'}>
                {value
                  ? translate('ui.login_successful')
                  : translate('ui.sign_in_failed')}
              </Typography.Text>
            ),
          },
          {
            title: translate('ui.operation_time'),
            dataIndex: 'createdAt',
            width: 190,
            render: formatTime,
          },
        ]}
      />
    </>
  );
}

export const logApps = {
  frp: translate('ui.frp_service'),
  openresty: 'OpenResty',
  mysql: 'MySQL',
  mariadb: 'MariaDB',
  postgresql: 'PostgreSQL',
  redis: 'Redis',
  php: 'PHP',
  mongodb: 'MongoDB',
  memcached: 'Memcached',
  docker: 'Docker',
  ftp: 'Pure-FTPd',
  rsync: 'Rsync',
  syncthing: 'Syncthing',
  cloudflared: 'Cloudflared',
  tailscale: 'Tailscale',
  clamav: 'ClamAV',
  fail2ban: 'Fail2ban',
  supervisor: 'Supervisor',
};
const instanceLogApps = new Set([
  'mysql',
  'mariadb',
  'postgresql',
  'redis',
  'mongodb',
  'memcached',
]);

type LogSourceRoute = {
  source?: string;
  onSourceChange: (source: string, replace?: boolean) => void;
};

export function ApplicationLogs({
  app,
  onChange,
  ...route
}: LogSourceRoute & {
  app: string;
  onChange: (app: string) => void;
}) {
  return (
    <div className="logs-split">
      <aside className="logs-sidebar">
        <Menu
          selectedKeys={[app]}
          items={Object.entries(logApps).map(([key, label]) => ({
            key,
            label,
          }))}
          onClick={({ key }) => onChange(key)}
        />
      </aside>
      <ApplicationLogView key={app} app={app} {...route} />
    </div>
  );
}

function ApplicationLogView({
  app,
  ...route
}: LogSourceRoute & { app: string }) {
  const [params, setParams] = useSearchParams();
  const php = app === 'php';
  const instances = instanceLogApps.has(app);
  const apps = useQuery({
    queryKey: ['software-catalog'],
    queryFn: ({ signal }) => catalog(signal),
    staleTime: 60000,
    enabled: php,
  });
  const targets = useQuery({
    queryKey: ['application-log-targets', app],
    queryFn: () => applicationLogTargets(app),
    enabled: instances,
  });
  const choices = php
    ? apps.data?.list
        .filter((row) => row.id.startsWith('php-') && row.installed)
        .map((row) => ({
          id: row.id,
          name: row.version ? `PHP ${row.version}` : row.name,
        }))
    : targets.data;
  const key = php ? 'version' : 'instance';
  const requested = params.get(key);
  const targetKey = (id: string) => (php ? id.replace(/^php-/, '') : id);
  const target =
    requested === null
      ? choices?.[0]?.id
      : choices?.find((row) => targetKey(row.id) === requested)?.id;
  const urlTarget = target ? targetKey(target) : undefined;
  const missing = requested !== null && !!choices && !target;
  useEffect(() => {
    if (!urlTarget || requested !== null) return;
    // 来源路由就绪后再补写默认目标，避免两次导航互相覆盖。
    if (!route.source) return;
    setParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        next.set(key, urlTarget);
        return next;
      },
      { replace: true },
    );
  }, [key, requested, route.source, setParams, urlTarget]);
  return (
    <>
      {missing && (
        <Alert
          type="warning"
          showIcon
          message={translate(
            'ui.the_version_or_instance_specified_by_the_link',
          )}
        />
      )}
      <ApplicationLogOutput
        key={target ?? app}
        app={app}
        target={target}
        {...route}
        targetLoading={php ? apps.isFetching : targets.isFetching}
        targetError={php ? apps.error : targets.error}
        enabled={!(php || instances) || !!target}
        selector={
          php || instances ? (
            <Select
              aria-label={
                php
                  ? translate('ui.php_version')
                  : translate('ui.instance_or_container')
              }
              placeholder={
                php
                  ? translate('ui.select_php_version')
                  : translate('ui.select_instance_or_container')
              }
              loading={php ? apps.isFetching : targets.isFetching}
              disabled={!choices?.length}
              style={{ minWidth: 160, maxWidth: '100%' }}
              options={choices?.map((row) => ({
                value: row.id,
                label: row.name,
              }))}
              value={target}
              onChange={(id) =>
                setParams((previous) => {
                  const next = new URLSearchParams(previous);
                  next.set(key, targetKey(id));
                  return next;
                })
              }
            />
          ) : undefined
        }
      />
    </>
  );
}

function ApplicationLogOutput({
  app,
  target,
  source: requested,
  onSourceChange,
  enabled,
  selector,
  targetLoading,
  targetError,
}: LogSourceRoute & {
  app: string;
  target?: string;
  enabled: boolean;
  selector?: React.ReactNode;
  targetLoading: boolean;
  targetError: Error | null;
}) {
  const { modal, message } = App.useApp();
  const isAdmin = useIsAdmin();
  const [keyword, setKeyword] = useState('');
  const sources = useQuery({
    queryKey: ['application-log-sources', app, target],
    queryFn: () => applicationSources(app, target),
    enabled,
  });
  const source = requested
    ? sources.data?.find((row) => row.id === requested)?.id
    : sources.data?.[0]?.id;
  useEffect(() => {
    if (source && !requested) onSourceChange(source, true);
  }, [onSourceChange, requested, source]);
  const text = useQuery({
    queryKey: ['application-log', app, target, source],
    queryFn: () => applicationLog(app, source!, target),
    enabled: enabled && !!source,
  });
  const logName = [app, target, source].filter(Boolean).join('-');
  return (
    <section>
      {targetError && <Alert type="error" message={targetError.message} />}
      {sources.error && <Alert type="error" message={sources.error.message} />}
      {requested && sources.data && !source && (
        <Alert
          type="warning"
          showIcon
          message={translate('ui.the_log_source_is_not_available_in_the')}
        />
      )}
      {!!sources.data?.length && (
        <Tabs
          type="card"
          activeKey={source}
          items={sources.data.map((row) => ({
            key: row.id,
            label: row.name,
          }))}
          onChange={(key) => {
            onSourceChange(key);
            setKeyword('');
          }}
        />
      )}
      <div className="logs-toolbar">
        <div className="logs-controls">
          {isAdmin && (
            <Tooltip
              title={
                text.data && !text.data.clearable
                  ? translate('ui.this_log_source_cannot_be_cleared_separately')
                  : undefined
              }
            >
              <Button
                disabled={!text.data?.clearable}
                onClick={() =>
                  modal.confirm({
                    title: translate('ui.empty_the_current_application_log'),
                    content: translate(
                      'ui.the_service_will_not_be_restarted_after_emptying',
                    ),
                    okButtonProps: { danger: true },
                    onOk: async () => {
                      await request(`/api/logs/apps/${app}/${source}`, {
                        method: 'DELETE',
                        params: { target },
                      });
                      void text.refetch();
                    },
                  })
                }
              >
                {translate('ui.clear_logs')}
              </Button>
            </Tooltip>
          )}
          <Button
            disabled={!source}
            onClick={() =>
              void downloadLogFile(
                `/api/logs/apps/${app}/${source}/download`,
                `${logName}.log`,
                { target },
              ).catch((error) => message.error(error.message))
            }
          >
            {translate('ui.export_log')}
          </Button>
          {selector}
        </div>
        <div className="logs-controls">
          <Input.Search
            key={`${app}-${source}`}
            className="logs-search"
            placeholder={translate('ui.please_enter_a_search_keyword')}
            allowClear
            onSearch={setKeyword}
          />
          <Button
            icon={<RotateCw size={16} strokeWidth={1.9} />}
            aria-label={translate('ui.refresh_application_log')}
            loading={targetLoading || sources.isFetching || text.isFetching}
            onClick={() => {
              if (enabled) void sources.refetch();
              if (source) void text.refetch();
            }}
          />
        </div>
      </div>
      {(!enabled && !targetLoading && !targetError) ||
      sources.data?.length === 0 ? (
        <Empty
          description={
            <span>
              {translate(
                'ui.the_application_of_uninstalled_or_temporarily_unread_logs',
              )}
              <Link to="/apps">{translate('ui.go_to_the_app_store')}</Link>
            </span>
          }
        />
      ) : (
        <LogOutput
          key={source}
          data={text.data}
          loading={targetLoading || sources.isFetching || text.isFetching}
          error={text.error}
          keyword={keyword}
        />
      )}
      {text.data?.truncated && (
        <Button
          type="link"
          onClick={() =>
            saveLogFile(text.data!.content, `${logName}-recent.log`)
          }
        >
          {translate('ui.save_current_log_snippet')}
        </Button>
      )}
    </section>
  );
}
