import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Descriptions,
  Drawer,
  Input,
  Modal,
  Select,
  Segmented,
  Tag,
  Typography,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import ContentSizedTable from '../../components/ContentSizedTable';
import {
  clearLogs,
  downloadLogFile,
  listLogs,
  type Filters,
  type OpLog,
} from '../../api/oplog';
import { request } from '../../api/client';
import TaskDrawer from '../../components/TaskDrawer';
import { useIsAdmin } from '../../stores/auth';
import { formatTime } from '../../utils/format';
import { moduleNames } from './shared';

const httpActions: Record<string, string> = {
  POST: translate('ui.submit'),
  PUT: translate('ui.update'),
  PATCH: translate('ui.edit_2'),
  DELETE: translate('ui.delete_3'),
};

function operationResult(row: OpLog) {
  if (row.phase === 'submitted')
    return { text: translate('ui.submitted'), color: 'processing' };
  if (row.phase === 'skipped')
    return { text: translate('ui.busy_skipping'), color: 'warning' };
  return row.success
    ? { text: translate('ui.success'), color: 'success' }
    : { text: translate('ui.failed'), color: 'error' };
}

export default function AuditLogs({
  login = false,
  siteId,
}: {
  login?: boolean;
  siteId?: string;
}) {
  const { modal, message } = App.useApp();
  const isAdmin = useIsAdmin();
  const [page, setPage] = useState(1),
    [size, setSize] = useState(10);
  const [filters, setFilters] = useState<Filters>({});
  const [selected, setSelected] = useState<OpLog>();
  const [task, setTask] = useState<string>();
  const [statistics, setStatistics] = useState(false);
  const current: Filters = {
    ...filters,
    kind: login ? 'login' : 'operation',
    ...(siteId ? { module: 'website', resourceId: siteId } : {}),
  };
  const query = useQuery({
    queryKey: ['oplogs', page, size, current],
    queryFn: () => listLogs(page, size, current),
    staleTime: 0,
    refetchOnMount: 'always',
  });
  const stats = useQuery({
    queryKey: ['oplog-stats', current],
    queryFn: () =>
      request<{ ip: string; count: number }[]>('/api/oplogs/stats', {
        params: current,
      }),
    enabled: statistics,
  });
  function filter(values: Partial<Filters>) {
    setFilters((previous) => ({ ...previous, ...values }));
    setPage(1);
  }
  function clear() {
    modal.confirm({
      title: translate('ui.empty_the_log_of_the_current_filter_range'),
      content: translate('ui.this_can_not_be_restored_after_deletion_the'),
      okText: translate('ui.clear_logs'),
      okButtonProps: { danger: true },
      onOk: async () => {
        const result = await clearLogs(0, current);
        message.success(
          translate('ui.cleared_article_records', result.deletedCount),
        );
        setPage(1);
        void query.refetch();
      },
    });
  }
  return (
    <>
      <div className="logs-toolbar">
        <div className="logs-controls">
          <Button
            onClick={() => void query.refetch()}
            loading={query.isFetching}
          >
            {translate('ui.refresh_logs')}
          </Button>
          <Button
            onClick={() =>
              void downloadLogFile(
                '/api/oplogs/export',
                login ? t('ui.login_audit_csv') : t('ui.operation_audit_csv'),
                current,
              ).catch((error) => message.error(error.message))
            }
          >
            {translate('ui.export_log')}
          </Button>
          {!siteId && isAdmin && (
            <Button onClick={clear}>{translate('ui.clear_logs')}</Button>
          )}
          {!login && !siteId && (
            <Button onClick={() => setStatistics(true)}>
              {translate('ui.ip_operations_statistics')}
            </Button>
          )}
        </div>
        <div className="logs-controls">
          {login ? (
            <Segmented
              value={filters.success || 'all'}
              options={[
                { value: 'all', label: translate('ui.all_2') },
                { value: 'true', label: translate('ui.login_successful') },
                { value: 'false', label: translate('ui.sign_in_failed') },
              ]}
              onChange={(value) =>
                filter({ success: value === 'all' ? undefined : String(value) })
              }
            />
          ) : (
            !siteId && (
              <Select
                aria-label={translate('ui.operation_type')}
                placeholder={translate('ui.all_operations_type')}
                allowClear
                style={{ width: 180 }}
                options={Object.entries(moduleNames).map(([value, label]) => ({
                  value,
                  label,
                }))}
                onChange={(module) => filter({ module })}
              />
            )
          )}
          <Input.Search
            className="logs-search"
            placeholder={translate('ui.please_enter_a_search_keyword')}
            allowClear
            onSearch={(keyword) => filter({ keyword })}
          />
        </div>
      </div>
      {query.error && (
        <Alert type="error" showIcon message={query.error.message} />
      )}
      {query.data?.warning && (
        <Alert type="warning" showIcon message={query.data.warning} />
      )}
      <ContentSizedTable<OpLog>
        fillColumn={login ? 'userAgent' : 'target'}
        className={login ? undefined : 'audit-operation-table'}
        rowKey="id"
        size="middle"
        loading={query.isLoading}
        dataSource={query.data?.list}
        onRow={(row) => ({
          onClick: () => setSelected(row),
          style: { cursor: 'pointer' },
        })}
        pagination={{
          current: page,
          pageSize: size,
          total: query.data?.total,
          showSizeChanger: true,
          showTotal: (total) => translate('ui.entries', total),
          onChange: (p, s) => {
            setPage(p);
            setSize(s);
          },
        }}
        columns={
          login
            ? [
                {
                  title: translate('ui.ip_address_attribution'),
                  dataIndex: 'ip',
                  width: 220,
                  render: (value, row) =>
                    row.location ? `${value}（${row.location}）` : value || '—',
                },
                {
                  title: translate('ui.user_agent'),
                  dataIndex: 'userAgent',
                  ellipsis: true,
                  render: (value) => value || '—',
                },
                {
                  title: translate('ui.login_status'),
                  dataIndex: 'success',
                  width: 130,
                  render: (value) => (
                    <Typography.Text
                      className="logs-status"
                      type={value ? 'success' : 'danger'}
                    >
                      {value
                        ? translate('ui.login_successful')
                        : translate('ui.sign_in_failed')}
                    </Typography.Text>
                  ),
                },
                {
                  title: translate('ui.time_2'),
                  dataIndex: 'createdAt',
                  width: 190,
                  render: (value) => (
                    <span className="logs-time">{formatTime(value)}</span>
                  ),
                },
              ]
            : [
                {
                  title: translate('ui.operation_time'),
                  dataIndex: 'createdAt',
                  render: (value) => (
                    <span className="logs-time">{formatTime(value)}</span>
                  ),
                },
                {
                  title: translate('ui.user_source'),
                  dataIndex: 'username',
                  width: 260,
                  render: (value, row) => (
                    <div className="audit-log-lines">
                      <span>{value || translate('ui.uncertified')}</span>
                      {row.ip && (
                        <Typography.Text type="secondary">
                          {row.ip}
                          {row.location ? `（${row.location}）` : ''}
                        </Typography.Text>
                      )}
                    </div>
                  ),
                },
                {
                  title: translate('ui.operation_type'),
                  dataIndex: 'module',
                  width: 144,
                  render: (value, row) => (
                    <div className="audit-log-lines">
                      <span>{moduleNames[value] || value}</span>
                      {siteId && (
                        <Typography.Text type="secondary">
                          {row.actionLabel ||
                            httpActions[row.action] ||
                            row.action}
                        </Typography.Text>
                      )}
                    </div>
                  ),
                },
                {
                  title: translate('ui.result'),
                  key: 'result',
                  width: 96,
                  render: (_, row) => {
                    const { text, color } = operationResult(row);
                    return (
                      <Tag color={color} className="audit-result">
                        {text}
                      </Tag>
                    );
                  },
                },
                {
                  title: translate('ui.details_2'),
                  dataIndex: 'target',
                  render: (target: string, row) => (
                    <div className="audit-log-lines">
                      <button
                        type="button"
                        className="audit-log-target"
                        onClick={(event) => {
                          event.stopPropagation();
                          setSelected(row);
                        }}
                        aria-label={
                          target
                            ? translate('ui.view_log_details_2', target)
                            : translate('ui.view_log_details')
                        }
                      >
                        {target?.split('\n').slice(0, 2).join(' · ') ||
                          translate('ui.view_details')}
                      </button>
                      {row.errorMsg && (
                        <Typography.Text
                          type="secondary"
                          className="audit-log-preview"
                        >
                          {row.errorMsg}
                        </Typography.Text>
                      )}
                    </div>
                  ),
                },
              ]
        }
      />
      <Drawer
        open={!!selected}
        onClose={() => setSelected(undefined)}
        title={translate('ui.log_details')}
        width="min(640px, 100vw)"
      >
        {selected && (
          <>
            <Descriptions
              column={1}
              styles={{
                content: {
                  overflowWrap: 'anywhere',
                  minWidth: 0,
                  whiteSpace: 'pre-wrap',
                },
              }}
              items={[
                {
                  key: 'user',
                  label: translate('ui.user'),
                  children: selected.username || translate('ui.uncertified'),
                },
                {
                  key: 'ip',
                  label: translate('ui.source_ip_2'),
                  children: selected.ip || '—',
                },
                {
                  key: 'agent',
                  label: translate('ui.user_agent'),
                  children: selected.userAgent || '—',
                },
                {
                  key: 'action',
                  label: translate('ui.operation_type'),
                  children: moduleNames[selected.module] || selected.module,
                },
                {
                  key: 'target',
                  label: translate('ui.details_2'),
                  children: selected.target || '—',
                },
                {
                  key: 'result',
                  label: translate('ui.phase_results'),
                  children: login
                    ? selected.success
                      ? translate('ui.login_successful')
                      : translate('ui.sign_in_failed')
                    : [selected.phase, operationResult(selected).text]
                        .filter(Boolean)
                        .join(' · '),
                },
                {
                  key: 'error',
                  label: translate('ui.error_summary'),
                  children: selected.errorMsg || '—',
                },
                {
                  key: 'time',
                  label: translate('ui.time_2'),
                  children: formatTime(selected.createdAt),
                },
              ]}
            />
            {selected.taskId && (
              <Button onClick={() => setTask(selected.taskId!)}>
                {translate('ui.view_associated_tasks')}
              </Button>
            )}
          </>
        )}
      </Drawer>
      <TaskDrawer
        taskId={task || null}
        open={!!task}
        title={translate('ui.associated_tasks')}
        onClose={() => setTask(undefined)}
      />
      <Modal
        title={translate(
          'ui.ip_operations_statistics_current_screening_range_first_100',
        )}
        open={statistics}
        onCancel={() => setStatistics(false)}
        footer={null}
      >
        {stats.error && <Alert type="error" message={stats.error.message} />}
        <ContentSizedTable
          fillColumn="ip"
          rowKey="ip"
          size="small"
          loading={stats.isLoading}
          dataSource={stats.data}
          columns={[
            {
              title: translate('ui.ip_address_2'),
              dataIndex: 'ip',
              render: (value) => value || t('ui.system_task'),
            },
            {
              title: translate('ui.number_of_operations'),
              dataIndex: 'count',
              width: 120,
            },
          ]}
          pagination={{ pageSize: 10 }}
        />
      </Modal>
    </>
  );
}
