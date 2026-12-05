import { t as translate } from '../../i18n';
import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { App, Button, Card, Space, Switch, Table, Tag, Typography } from 'antd';
import {
  listWAFSites,
  saveWAFSiteCDN,
  saveWAFSiteStatus,
  updateWAFSitePolicy,
  type WAFSitePolicy,
  type WAFSiteRow,
} from '../../api/waf';
import { useIsAdmin } from '../../stores/auth';
import { SiteWAFConfigModal } from './GlobalSettings';

const PROJECT_TYPE_LABELS: Record<string, string> = {
  php: 'PHP',
  proxy: translate('ui.reverse_proxy'),
  go: 'Go',
  python: 'Python',
  nodejs: 'Node.js',
  java: 'Java',
  static: translate('ui.static'),
};

const PROJECT_TYPE_COLORS: Record<string, string> = {
  php: 'blue',
  python: 'gold',
  go: 'cyan',
  nodejs: 'green',
  java: 'geekblue',
  proxy: 'purple',
  static: 'default',
};

export default function Sites() {
  const { message } = App.useApp();
  const isAdmin = useIsAdmin();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [editing, setEditing] = useState<WAFSiteRow | null>(null);
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);

  const sitesQuery = useQuery({
    queryKey: ['waf-sites', page, size],
    queryFn: ({ signal }) => listWAFSites(page, size, signal),
  });

  const quickToggle = useMutation({
    mutationFn: async (
      payload:
        | { siteId: string; policy: WAFSitePolicy }
        | { siteId: string; enabled: boolean },
    ) => {
      if ('policy' in payload) {
        await updateWAFSitePolicy(payload.siteId, payload.policy);
      } else {
        await saveWAFSiteStatus(payload.siteId, payload.enabled);
      }
    },
    onSuccess: async (_, { siteId }) => {
      message.success(
        translate('ui.the_site_protection_status_has_been_updated'),
      );
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['waf-sites'] }),
        queryClient.invalidateQueries({
          queryKey: ['waf-site-config', siteId],
        }),
        queryClient.invalidateQueries({ queryKey: ['waf-overview'] }),
      ]);
    },
  });

  const cdnToggle = useMutation({
    mutationFn: ({ siteId, enabled }: { siteId: string; enabled: boolean }) =>
      saveWAFSiteCDN(siteId, { enabled }),
    onSuccess: (_, { siteId }) => {
      void queryClient.invalidateQueries({ queryKey: ['waf-sites'] });
      void queryClient.invalidateQueries({
        queryKey: ['waf-site-config', siteId],
      });
    },
  });

  function updateRowPolicy(
    row: WAFSiteRow,
    updater: (next: WAFSitePolicy) => void,
  ) {
    const next: WAFSitePolicy = {
      ...row.policy,
      inheritGlobal: false,
    };
    updater(next);
    quickToggle.mutate({ siteId: row.siteId, policy: next });
  }

  return (
    <Card title={translate('ui.website_protection')}>
      <Table
        rowKey="siteId"
        scroll={{ x: 'max-content' }}
        loading={sitesQuery.isLoading}
        dataSource={sitesQuery.data?.list ?? []}
        pagination={{
          current: page,
          pageSize: size,
          total: sitesQuery.data?.total,
          showSizeChanger: true,
          hideOnSinglePage: true,
          onChange(next, nextSize) {
            setPage(nextSize === size ? next : 1);
            setSize(nextSize);
          },
        }}
        locale={{ emptyText: translate('ui.website_not_hosted') }}
        columns={[
          {
            title: translate('ui.site'),
            render: (_, row) => (
              <Space direction="vertical" size={2}>
                <Space size={6}>
                  <Typography.Text strong>{row.name}</Typography.Text>
                  <Tag
                    color={PROJECT_TYPE_COLORS[row.projectType] ?? 'processing'}
                  >
                    {PROJECT_TYPE_LABELS[row.projectType] ?? row.projectType}
                  </Tag>
                </Space>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {row.domains.slice(0, 3).join('、') || '-'}
                </Typography.Text>
              </Space>
            ),
          },
          {
            title: translate('ui.total_number_of_interceptions'),
            dataIndex: 'totalBlocked',
            width: 100,
            render: (v: number) => (
              <Tag color={v > 0 ? 'red' : 'default'}>{v ?? 0}</Tag>
            ),
          },
          {
            title: translate('ui.prohibited_from_abroad'),
            width: 86,
            render: (_, row) => (
              <Switch
                size="small"
                checked={!!row.policy.geoBlockForeign}
                loading={quickToggle.isPending}
                onChange={(checked) =>
                  updateRowPolicy(row, (p) => {
                    p.geoBlockForeign = checked;
                    if (checked) p.geoBlockDomestic = false;
                  })
                }
              />
            ),
          },
          {
            title: translate('ui.prohibited_domestic'),
            width: 86,
            render: (_, row) => (
              <Switch
                size="small"
                checked={!!row.policy.geoBlockDomestic}
                loading={quickToggle.isPending}
                onChange={(checked) =>
                  updateRowPolicy(row, (p) => {
                    p.geoBlockDomestic = checked;
                    if (checked) p.geoBlockForeign = false;
                  })
                }
              />
            ),
          },
          {
            title: translate('ui.cdn_protection'),
            width: 100,
            render: (_, row) => (
              <Switch
                aria-label={translate('ui.cdn_protection_2', row.name)}
                size="small"
                checked={row.policy.cdnEnabled}
                disabled={!isAdmin}
                loading={
                  cdnToggle.isPending &&
                  cdnToggle.variables?.siteId === row.siteId
                }
                onChange={(enabled) =>
                  cdnToggle.mutate({ siteId: row.siteId, enabled })
                }
              />
            ),
          },
          {
            title: translate('ui.reptile_protection'),
            width: 90,
            render: (_, row) => (
              <Switch
                size="small"
                checked={!!row.policy.crawlerProtect}
                loading={quickToggle.isPending}
                onChange={(checked) =>
                  updateRowPolicy(row, (p) => {
                    p.crawlerProtect = checked;
                  })
                }
              />
            ),
          },
          {
            title: translate('ui.cc_defense'),
            width: 86,
            render: (_, row) => (
              <Switch
                size="small"
                checked={!!row.policy.ccEnabled}
                loading={quickToggle.isPending}
                onChange={(checked) =>
                  updateRowPolicy(row, (p) => {
                    p.ccEnabled = checked;
                  })
                }
              />
            ),
          },
          {
            title: translate('ui.status_3'),
            width: 192,
            render: (_, row) => (
              <Space size={6}>
                <Switch
                  size="small"
                  aria-label={translate('ui.protection', row.name)}
                  checked={row.effectiveMode !== 'off'}
                  loading={quickToggle.isPending}
                  onChange={(enabled) =>
                    quickToggle.mutate({ siteId: row.siteId, enabled })
                  }
                />
                <Tag color={row.policy.inheritGlobal ? 'blue' : 'default'}>
                  {row.policy.inheritGlobal
                    ? translate('ui.use_global_settings_2')
                    : translate('ui.custom_settings')}
                </Tag>
                {row.effectiveMode === 'block' ? (
                  <Tag color="green">{translate('ui.blocked_2')}</Tag>
                ) : row.effectiveMode === 'observe' ? (
                  <Tag color="gold">{translate('ui.monitor')}</Tag>
                ) : null}
              </Space>
            ),
          },
          {
            title: translate('ui.actions_2'),
            width: 150,
            render: (_, row) => (
              <Space size={4}>
                <Button
                  type="link"
                  size="small"
                  onClick={() =>
                    navigate(
                      `/waf/events?siteId=${encodeURIComponent(row.siteId)}`,
                    )
                  }
                >
                  {translate('ui.blocked_requests')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  onClick={() => setEditing(row)}
                >
                  {translate('ui.settings_2')}
                </Button>
              </Space>
            ),
          },
        ]}
      />

      <SiteWAFConfigModal
        siteId={editing?.siteId}
        siteName={editing?.name}
        open={editing != null}
        onClose={() => setEditing(null)}
      />
    </Card>
  );
}
