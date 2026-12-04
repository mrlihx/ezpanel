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
  proxy: '反向代理',
  go: 'Go',
  python: 'Python',
  nodejs: 'Node.js',
  java: 'Java',
  static: '静态',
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
      message.success('网站防护状态已更新');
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
    <Card title="网站防护">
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
        locale={{ emptyText: '暂无托管网站' }}
        columns={[
          {
            title: '站点',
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
            title: '总拦截次数',
            dataIndex: 'totalBlocked',
            width: 100,
            render: (v: number) => (
              <Tag color={v > 0 ? 'red' : 'default'}>{v ?? 0}</Tag>
            ),
          },
          {
            title: '禁国外',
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
            title: '禁国内',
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
            title: 'CDN 防护',
            width: 100,
            render: (_, row) => (
              <Switch
                aria-label={`${row.name} CDN 防护`}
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
            title: '爬虫防护',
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
            title: 'CC防御',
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
            title: '状态',
            width: 192,
            render: (_, row) => (
              <Space size={6}>
                <Switch
                  size="small"
                  aria-label={`${row.name} 防护`}
                  checked={row.effectiveMode !== 'off'}
                  loading={quickToggle.isPending}
                  onChange={(enabled) =>
                    quickToggle.mutate({ siteId: row.siteId, enabled })
                  }
                />
                <Tag color={row.policy.inheritGlobal ? 'blue' : 'default'}>
                  {row.policy.inheritGlobal ? '跟随全局' : '独立配置'}
                </Tag>
                {row.effectiveMode === 'block' ? (
                  <Tag color="green">拦截</Tag>
                ) : row.effectiveMode === 'observe' ? (
                  <Tag color="gold">观察</Tag>
                ) : null}
              </Space>
            ),
          },
          {
            title: '操作',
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
                  拦截记录
                </Button>
                <Button
                  type="link"
                  size="small"
                  onClick={() => setEditing(row)}
                >
                  设置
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
