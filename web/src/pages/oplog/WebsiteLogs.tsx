import { t as translate } from '../../i18n';
import { useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Col,
  DatePicker,
  Empty,
  Input,
  Row,
  Segmented,
  Select,
  Statistic,
  Tabs,
  Typography,
} from 'antd';
import { RotateCw } from 'lucide-react';
import { useQuery } from '@tanstack/react-query';
import { useSearchParams } from 'react-router-dom';
import ContentSizedTable from '../../components/ContentSizedTable';
import { request } from '../../api/client';
import { clearSiteLog } from '../../api/website';
import { downloadLogFile, type TextLog } from '../../api/oplog';
import { useRememberedTab } from '../../hooks/useRememberedTab';
import { useAuth } from '../../stores/auth';
import AuditLogs from './AuditLogs';
import SiteLogLocation from '../website/SiteLogLocation';
import WebsiteLogContent from '../website/WebsiteLogContent';
import { formatSize } from '../../utils/format';

type LogFilter = { keyword?: string; startTime?: string; endTime?: string };
export default function WebsiteLogs({
  section,
  onChange,
}: {
  section: string;
  onChange: (tab: string) => void;
}) {
  const [params, setParams] = useSearchParams();
  const selected = params.get('site');
  const sites = useQuery({
    queryKey: ['log-sites'],
    queryFn: () =>
      request<{ id: string; name: string; logDirectory: string }[]>(
        '/api/logs/sites',
      ),
  });
  const { tab: savedSite, loading } = useRememberedTab(
    'oplogSite',
    selected,
    sites.data?.map(({ id }) => id) ?? [],
  );
  const site = loading
    ? undefined
    : sites.data?.find(({ id }) => id === (selected ?? savedSite));
  const id = site?.id;
  useEffect(() => {
    if (!id || selected !== null) return;
    setParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        next.set('site', id);
        return next;
      },
      { replace: true },
    );
  }, [id, selected, setParams]);
  return (
    <>
      <div className="logs-controls">
        <Typography.Text>{translate('ui.website')}</Typography.Text>
        <Select
          aria-label={translate('ui.select_website')}
          showSearch
          optionFilterProp="label"
          placeholder={translate('ui.select_the_website')}
          value={id}
          style={{ width: 280, maxWidth: '100%' }}
          options={sites.data?.map((site) => ({
            value: site.id,
            label: site.name,
          }))}
          onChange={(next) =>
            setParams((previous) => {
              const query = new URLSearchParams(previous);
              query.set('site', next);
              return query;
            })
          }
        />
      </div>
      {sites.error && <Alert type="error" message={sites.error.message} />}
      {!id && !sites.isFetching && !loading ? (
        <Empty
          description={
            selected !== null
              ? translate('ui.the_link_specifies_that_the_website_does_not')
              : translate('ui.no_website_available_at_this_time')
          }
        />
      ) : (
        site && (
          <SiteLogs
            key={site.id}
            id={site.id}
            directory={site.logDirectory}
            section={section}
            onChange={onChange}
          />
        )
      )}
    </>
  );
}
function SiteLogs({
  id,
  directory,
  section,
  onChange,
}: {
  id: string;
  directory: string;
  section: string;
  onChange: (tab: string) => void;
}) {
  const { modal, message } = App.useApp();
  const timezone = useAuth((state) => state.user?.timezone ?? 'Asia/Shanghai');
  const [logKind, setKind] = useState<'access' | 'error'>('access');
  const kind = section === 'analysis' ? 'access' : logKind;
  const [filters, setFilters] = useState<LogFilter>({});
  const url = `/api/websites/${encodeURIComponent(id)}/logs`;
  const query = useQuery({
    queryKey: ['website-log-view', id, kind, filters],
    queryFn: () =>
      request<TextLog>(url, {
        params: { type: kind, lines: 1000, ...filters },
      }),
    enabled: section === 'logs' || section === 'analysis',
    staleTime: 0,
    refetchOnMount: 'always',
  });
  function clear(all = false) {
    modal.confirm({
      title: all
        ? translate('ui.clear_access_to_and_error_logs_on_this')
        : translate('ui.empty_the_current_website_log'),
      content: translate('ui.only_emptys_the_log_of_the_current_site'),
      okButtonProps: { danger: true },
      onOk: async () => {
        if (all) {
          await clearSiteLog(id, 'access');
          await clearSiteLog(id, 'error');
        } else await clearSiteLog(id, kind);
        void query.refetch();
      },
    });
  }
  const records = (query.data?.content || '').split('\n').flatMap((line) => {
    const match =
      /^(\S+) .*?\[([^\]]+)\] "\S+ (\S+)(?: [^"]*)?" (\d{3}) (\d+|-)/.exec(
        line,
      );
    return match
      ? [
          {
            ip: match[1],
            url: match[3],
            status: match[4],
            bytes: match[5] === '-' ? 0 : Number(match[5]),
          },
        ]
      : [];
  });
  const statuses = new Map<string, number>(),
    addresses = new Map<string, number>(),
    urls = new Map<string, number>();
  for (const record of records) {
    statuses.set(record.status, (statuses.get(record.status) || 0) + 1);
    addresses.set(record.ip, (addresses.get(record.ip) || 0) + 1);
    urls.set(record.url, (urls.get(record.url) || 0) + 1);
  }
  const rank = (values: Map<string, number>) =>
    [...values]
      .map(([name, count]) => ({ name, count }))
      .sort((a, b) => b.count - a.count);
  return (
    <>
      <SiteLogLocation directory={directory} />
      <Tabs
        type="card"
        activeKey={section}
        onChange={onChange}
        items={[
          { key: 'logs', label: translate('ui.website_logs') },
          { key: 'operations', label: translate('ui.audit_logs_2') },
          { key: 'analysis', label: translate('ui.web_log_analysis') },
        ]}
      />
      {section === 'operations' ? (
        <AuditLogs key={id} siteId={id} />
      ) : (
        <>
          <div className="logs-toolbar">
            <div className="logs-controls">
              <Button onClick={() => clear()}>
                {translate('ui.clear_current_logs')}
              </Button>
              <Button
                onClick={() =>
                  void downloadLogFile(`${url}/download`, `${id}-${kind}.log`, {
                    type: kind,
                    ...filters,
                  }).catch((error) => message.error(error.message))
                }
              >
                {translate('ui.export_log')}
              </Button>
            </div>
            <div className="logs-controls">
              {section === 'logs' && (
                <Segmented
                  value={kind}
                  options={[
                    { value: 'access', label: translate('ui.runtime_logs') },
                    { value: 'error', label: translate('ui.abnormal_log') },
                  ]}
                  onChange={(value) => setKind(value as 'access' | 'error')}
                />
              )}
              <DatePicker.RangePicker
                showTime
                style={{ maxWidth: '100%' }}
                onChange={(range) =>
                  setFilters((previous) => ({
                    ...previous,
                    startTime: range?.[0]?.tz(timezone, true).toISOString(),
                    endTime: range?.[1]?.tz(timezone, true).toISOString(),
                  }))
                }
              />
              <Input.Search
                className="logs-search"
                placeholder={translate('ui.please_enter_a_search_keyword')}
                allowClear
                onSearch={(keyword) =>
                  setFilters((previous) => ({ ...previous, keyword }))
                }
              />
              <Button
                icon={<RotateCw size={16} strokeWidth={1.9} />}
                aria-label={translate('ui.refresh_website_log')}
                loading={query.isFetching}
                onClick={() => void query.refetch()}
              />
            </div>
          </div>
          {section === 'logs' ? (
            <>
              {query.error && (
                <Alert type="error" showIcon message={query.error.message} />
              )}
              {query.data && (
                <Typography.Text type="secondary">
                  {translate('ui.log_size')}
                  {formatSize(query.data.size)}
                </Typography.Text>
              )}
              <WebsiteLogContent
                key={kind}
                content={query.data?.content}
                downloadPath={query.data?.path}
                downloadSize={query.data?.size}
                loading={query.isFetching}
                truncated={query.data?.truncated}
                dark
                fill
              >
                {!query.isPending && !query.isError && (
                  <Empty
                    image={Empty.PRESENTED_IMAGE_SIMPLE}
                    description={translate('ui.no_logbook_at_this_time')}
                  />
                )}
              </WebsiteLogContent>
            </>
          ) : (
            <>
              {query.error && (
                <Alert type="error" message={query.error.message} />
              )}
              <Typography.Paragraph type="secondary">
                {translate('ui.statistics_the_most_recent_1_000_line_access')}
              </Typography.Paragraph>
              <Row gutter={[24, 16]} style={{ marginBlock: 24 }}>
                <Col xs={12} md={6}>
                  <Statistic
                    title={translate('ui.number_of_requests')}
                    value={records.length}
                  />
                </Col>
                <Col xs={12} md={6}>
                  <Statistic
                    title={translate('ui.independent_ip')}
                    value={addresses.size}
                  />
                </Col>
                <Col xs={12} md={6}>
                  <Statistic
                    title={translate('ui.unusual_requests_4x5_xx')}
                    value={
                      records.filter((row) => Number(row.status) >= 400).length
                    }
                  />
                </Col>
                <Col xs={12} md={6}>
                  <Statistic
                    title={translate('ui.response_flow')}
                    value={formatSize(
                      records.reduce((sum, row) => sum + row.bytes, 0),
                    )}
                  />
                </Col>
              </Row>
              <Row gutter={[24, 16]}>
                {[
                  { title: translate('ui.status_code'), data: rank(statuses) },
                  { title: translate('ui.access_ip'), data: rank(addresses) },
                  { title: translate('ui.request_path'), data: rank(urls) },
                ].map((item) => (
                  <Col xs={24} lg={8} key={item.title}>
                    <ContentSizedTable
                      fillColumn="name"
                      size="small"
                      rowKey="name"
                      dataSource={item.data}
                      loading={query.isLoading}
                      columns={[
                        {
                          title: item.title,
                          dataIndex: 'name',
                          ellipsis: true,
                        },
                        {
                          title: translate('ui.requests'),
                          dataIndex: 'count',
                          width: 90,
                        },
                      ]}
                      pagination={{ pageSize: 10, hideOnSinglePage: true }}
                    />
                  </Col>
                ))}
              </Row>
            </>
          )}
        </>
      )}
    </>
  );
}
