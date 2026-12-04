import { useState } from 'react';
import { useDebouncedValue } from '../../hooks/useDebouncedValue';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Flex,
  Input,
  Modal,
  Popconfirm,
  Radio,
  Space,
  Table,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import { Download, Plus, Trash2, Upload } from 'lucide-react';
import {
  clearWAFList,
  getWAFList,
  importWAFList,
  deleteWAFListItem,
  type WAFListKind,
} from '../../api/waf';
import { MONO_FONT, SPACING } from '../../styles/tokens';

const LIST_TABS: {
  key: WAFListKind;
  label: string;
  placeholder: string;
  hint: string;
}[] = [
  {
    key: 'allow_ip',
    label: 'IP 白名单',
    placeholder: '192.168.1.10\n10.0.0.0/8\n192.168.2.1-192.168.2.100',
    hint: '支持单个 IPv4/IPv6、CIDR 网段（如 10.0.0.0/8）或 IP 段（如 192.168.1.10-192.168.1.50）。白名单优先级最高，命中后直接放行。',
  },
  {
    key: 'deny_ip',
    label: 'IP 黑名单',
    placeholder: '1.2.3.4\n45.10.0.0/16\n198.51.100.1-198.51.100.50',
    hint: '支持单个 IPv4/IPv6、CIDR 网段或 IP 段，命中后 444 直接断开连接，并自动联动系统防火墙永久拦截。',
  },
  {
    key: 'allow_ua',
    label: 'UA 白名单',
    placeholder: 'MyTrustedMonitor/1.0\nInternalHealthCheck',
    hint: '按 User-Agent 子串匹配（不区分大小写），命中后豁免非浏览器拦截与 CC 限频检测（仍受黑名单与漏洞规则检查）。',
  },
  {
    key: 'deny_ua',
    label: 'UA 黑名单',
    placeholder: 'BadCrawler\nScrapy',
    hint: '按 User-Agent 子串匹配（不区分大小写），命中后 444 直接断开连接。',
  },
  {
    key: 'allow_url',
    label: 'URL 白名单',
    placeholder: '/api/public/\n/healthz',
    hint: '以 / 开头的 URL 路径前缀，命中后跳过 WAF 拦截检测。',
  },
  {
    key: 'deny_url',
    label: 'URL 黑名单',
    placeholder: '/phpMyAdmin\n/admin/debug',
    hint: '以 / 开头的 URL 路径前缀（不可为根路径 /），命中后 444 直接断开连接。',
  },
];

function splitLines(text: string): string[] {
  return (text || '')
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean);
}

export default function BlackWhiteLists() {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [activeKind, setActiveKind] = useState<WAFListKind>('allow_ip');
  const [keyword, setKeyword] = useState('');
  const [page, setPage] = useState(1);
  const search = useDebouncedValue(keyword.trim());
  const [addOpen, setAddOpen] = useState(false);
  const [addText, setAddText] = useState('');
  const [addRemark, setAddRemark] = useState('');
  const [importOpen, setImportOpen] = useState(false);
  const [importText, setImportText] = useState('');
  const [importMode, setImportMode] = useState<'append' | 'replace'>('append');

  const meta = LIST_TABS.find((t) => t.key === activeKind)!;

  const listQuery = useQuery({
    queryKey: ['waf-list', activeKind, search, page],
    queryFn: ({ signal }) =>
      getWAFList(activeKind, { page, page_size: 20, keyword: search }, signal),
  });

  const saveMutation = useMutation({
    mutationFn: (payload: {
      list: string[];
      remarks?: Record<string, string>;
    }) => importWAFList(activeKind, payload.list, 'append', payload.remarks),
    onSuccess: () => {
      message.success('名单已更新并热生效');
      void queryClient.invalidateQueries({
        queryKey: ['waf-list', activeKind],
      });
      void queryClient.invalidateQueries({ queryKey: ['waf-config'] });
    },
  });

  const importMutation = useMutation({
    mutationFn: (payload: { list: string[]; mode: 'append' | 'replace' }) =>
      importWAFList(activeKind, payload.list, payload.mode),
    onSuccess: () => {
      message.success('名单导入成功');
      setImportOpen(false);
      setImportText('');
      void queryClient.invalidateQueries({
        queryKey: ['waf-list', activeKind],
      });
      void queryClient.invalidateQueries({ queryKey: ['waf-config'] });
    },
  });

  const clearMutation = useMutation({
    mutationFn: clearWAFList,
    onSuccess: async (_, kind) => {
      const filters = { queryKey: ['waf-list', kind] };
      await queryClient.cancelQueries(filters);
      queryClient.setQueriesData<Awaited<ReturnType<typeof getWAFList>>>(
        filters,
        { list: [], remarks: {}, total: 0, count: 0 },
      );
      void queryClient.invalidateQueries({
        queryKey: ['waf-config'],
        refetchType: 'none',
      });
      message.success('已清空当前名单');
    },
  });

  const items = listQuery.data?.list ?? [];
  const remarks = listQuery.data?.remarks ?? {};

  function handleAdd() {
    const entries = splitLines(addText);
    if (entries.length === 0) {
      message.warning('请输入至少一条记录');
      return;
    }
    const remark = addRemark.trim();
    saveMutation.mutate(
      {
        list: entries,
        remarks: remark
          ? Object.fromEntries(entries.map((entry) => [entry, remark]))
          : undefined,
      },
      {
        onSuccess: () => {
          setAddOpen(false);
          setAddText('');
          setAddRemark('');
        },
      },
    );
  }

  async function handleRemove(target: string) {
    const kind = activeKind;
    const { count } = await deleteWAFListItem(kind, target);
    const filters = { queryKey: ['waf-list', kind] };
    await queryClient.cancelQueries(filters);
    queryClient.setQueriesData<Awaited<ReturnType<typeof getWAFList>>>(
      filters,
      (data) => {
        if (!data) return data;
        const list = data.list.filter((item) => item !== target);
        const remarks = { ...data.remarks };
        delete remarks[target];
        return {
          list,
          remarks,
          count,
          total: Math.max(0, data.total - data.list.length + list.length),
        };
      },
    );
    void queryClient.invalidateQueries({ ...filters, refetchType: 'none' });
    void queryClient.invalidateQueries({
      queryKey: ['waf-config'],
      refetchType: 'none',
    });
    message.success('名单条目已删除');
  }

  async function handleExport() {
    const { list } = await getWAFList(activeKind);
    const content = list.join('\n');
    const blob = new Blob([content], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `waf-${activeKind}.txt`;
    a.click();
    URL.revokeObjectURL(url);
    message.success('已导出当前名单');
  }

  function handleImportSubmit() {
    let entries: string[] = [];
    const trimmed = importText.trim();
    if (trimmed.startsWith('[')) {
      try {
        const arr = JSON.parse(trimmed);
        if (Array.isArray(arr)) {
          entries = arr.map((v) => String(v).trim()).filter(Boolean);
        }
      } catch {
        message.error('JSON 数组格式无效');
        return;
      }
    } else {
      entries = splitLines(trimmed);
    }
    if (entries.length === 0) {
      message.warning('导入内容为空');
      return;
    }
    importMutation.mutate({ list: entries, mode: importMode });
  }

  return (
    <Card size="small">
      <Tabs
        activeKey={activeKind}
        onChange={(k) => {
          setActiveKind(k as WAFListKind);
          setKeyword('');
          setPage(1);
        }}
        items={LIST_TABS.map((t) => ({ key: t.key, label: t.label }))}
      />

      <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
        <Alert type="info" showIcon message={meta.hint} />

        <Flex
          justify="space-between"
          align="center"
          wrap="wrap"
          gap={SPACING.sm}
        >
          <Space wrap>
            <Input.Search
              allowClear
              placeholder={`搜索${meta.label}`}
              value={keyword}
              onChange={(e) => {
                setKeyword(e.target.value);
                setPage(1);
              }}
              style={{ width: 240 }}
            />
            <Tag>共 {listQuery.data?.count ?? 0} 条</Tag>
          </Space>

          <Space wrap>
            <Button
              type="primary"
              icon={<Plus size={14} />}
              onClick={() => setAddOpen(true)}
            >
              添加
            </Button>
            <Button
              icon={<Upload size={14} />}
              onClick={() => setImportOpen(true)}
            >
              导入
            </Button>
            <Button
              icon={<Download size={14} />}
              disabled={!listQuery.data?.count}
              onClick={handleExport}
            >
              导出
            </Button>
            <Popconfirm
              title={`确认清空「${meta.label}」？`}
              onConfirm={() => clearMutation.mutate(activeKind)}
            >
              <Button
                danger
                icon={<Trash2 size={14} />}
                loading={clearMutation.isPending}
                disabled={!listQuery.data?.count}
              >
                清空
              </Button>
            </Popconfirm>
          </Space>
        </Flex>

        {listQuery.error && (
          <Alert type="error" message={listQuery.error.message} />
        )}
        <Table
          size="small"
          rowKey={(item) => item}
          loading={listQuery.isLoading}
          dataSource={items}
          pagination={{
            current: page,
            pageSize: 20,
            total: listQuery.data?.total,
            showSizeChanger: false,
            onChange: setPage,
          }}
          columns={[
            {
              title: meta.label,
              render: (_, record: string) => (
                <Typography.Text copyable style={{ fontFamily: MONO_FONT }}>
                  {record}
                </Typography.Text>
              ),
            },
            {
              title: '备注',
              width: 240,
              ellipsis: true,
              render: (_, record: string) => remarks[record] || '-',
            },
            {
              title: '操作',
              width: 100,
              align: 'right',
              render: (_, record: string) => (
                <Popconfirm
                  title="确认移除该条目？"
                  onConfirm={() => handleRemove(record)}
                >
                  <Button size="small" type="link" danger>
                    删除
                  </Button>
                </Popconfirm>
              ),
            },
          ]}
        />
      </Space>

      <Modal
        open={addOpen}
        title={`添加${meta.label}`}
        okText="保存"
        confirmLoading={saveMutation.isPending}
        onOk={handleAdd}
        onCancel={() => setAddOpen(false)}
      >
        <Space direction="vertical" size={12} style={{ width: '100%' }}>
          <Input.TextArea
            rows={6}
            value={addText}
            onChange={(e) => setAddText(e.target.value)}
            placeholder={`每行一条：\n${meta.placeholder}`}
            style={{ fontFamily: MONO_FONT }}
          />
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <span style={{ width: 42, flexShrink: 0, color: '#666' }}>
              备注
            </span>
            <Input
              value={addRemark}
              onChange={(e) => setAddRemark(e.target.value)}
              placeholder="可选，例如：恶意扫描 / 自动封禁原因"
              maxLength={120}
            />
          </div>
        </Space>
      </Modal>

      <Modal
        open={importOpen}
        title={`导入${meta.label}`}
        okText="确认导入"
        confirmLoading={importMutation.isPending}
        onOk={handleImportSubmit}
        onCancel={() => setImportOpen(false)}
      >
        <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
          <Radio.Group
            value={importMode}
            onChange={(e) => setImportMode(e.target.value)}
            options={[
              { value: 'append', label: '追加到现有列表' },
              { value: 'replace', label: '覆盖现有列表' },
            ]}
          />
          <input
            type="file"
            accept=".txt,.json,text/plain,application/json"
            onChange={(e) => {
              const file = e.target.files?.[0];
              if (!file) return;
              void file.text().then((txt) => setImportText(txt));
            }}
          />
          <Input.TextArea
            rows={8}
            value={importText}
            onChange={(e) => setImportText(e.target.value)}
            placeholder="支持每行一条的纯文本或 JSON 字符串数组"
            style={{ fontFamily: MONO_FONT }}
          />
        </Space>
      </Modal>
    </Card>
  );
}
