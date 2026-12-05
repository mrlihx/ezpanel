import { t as translate } from '../../i18n';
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
    label: translate('ui.ip_white_list'),
    placeholder: '192.168.1.10\n10.0.0.0/8\n192.168.2.1-192.168.2.100',
    hint: translate('ui.supports_individual_ipv4_ipv6_cidr_web_segments_e'),
  },
  {
    key: 'deny_ip',
    label: translate('ui.ip_blacklist'),
    placeholder: '1.2.3.4\n45.10.0.0/16\n198.51.100.1-198.51.100.50',
    hint: translate('ui.supports_single_ipv4_ipv6_cidr_or_ip_segments'),
  },
  {
    key: 'allow_ua',
    label: translate('ui.ua_white_list'),
    placeholder: 'MyTrustedMonitor/1.0\nInternalHealthCheck',
    hint: translate(
      'ui.matching_the_user_agent_substring_without_case_sensitive',
    ),
  },
  {
    key: 'deny_ua',
    label: translate('ui.ua_blacklist'),
    placeholder: 'BadCrawler\nScrapy',
    hint: translate(
      'ui.matches_the_user_agent_substring_without_case_sensitive',
    ),
  },
  {
    key: 'allow_url',
    label: translate('ui.url_white_list'),
    placeholder: '/api/public/\n/healthz',
    hint: translate('ui.url_path_prefix_with_starter_skip_waf_intercept'),
  },
  {
    key: 'deny_url',
    label: translate('ui.url_blacklist'),
    placeholder: '/phpMyAdmin\n/admin/debug',
    hint: translate('ui.url_path_prefix_not_a_root_path_starting'),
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
      message.success(translate('ui.the_list_has_been_updated_and_is_in'));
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
      message.success(translate('ui.list_import_succeeded'));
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
      message.success(translate('ui.current_list_cleared'));
    },
  });

  const items = listQuery.data?.list ?? [];
  const remarks = listQuery.data?.remarks ?? {};

  function handleAdd() {
    const entries = splitLines(addText);
    if (entries.length === 0) {
      message.warning(translate('ui.please_enter_at_least_one_record'));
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
    message.success(translate('ui.list_entries_deleted'));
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
    message.success(translate('ui.exported_current_list'));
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
        message.error(translate('ui.invalid_json_array_format'));
        return;
      }
    } else {
      entries = splitLines(trimmed);
    }
    if (entries.length === 0) {
      message.warning(translate('ui.import_content_as_empty'));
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
              placeholder={translate('ui.search_3', meta.label)}
              value={keyword}
              onChange={(e) => {
                setKeyword(e.target.value);
                setPage(1);
              }}
              style={{ width: 240 }}
            />
            <Tag>
              {translate('ui.total')}
              {listQuery.data?.count ?? 0}
              {translate('ui.article')}
            </Tag>
          </Space>

          <Space wrap>
            <Button
              type="primary"
              icon={<Plus size={14} />}
              onClick={() => setAddOpen(true)}
            >
              {translate('ui.add_2')}
            </Button>
            <Button
              icon={<Upload size={14} />}
              onClick={() => setImportOpen(true)}
            >
              {translate('ui.import_2')}
            </Button>
            <Button
              icon={<Download size={14} />}
              disabled={!listQuery.data?.count}
              onClick={handleExport}
            >
              {translate('ui.export')}
            </Button>
            <Popconfirm
              title={translate('ui.confirm_emptiness', meta.label)}
              onConfirm={() => clearMutation.mutate(activeKind)}
            >
              <Button
                danger
                icon={<Trash2 size={14} />}
                loading={clearMutation.isPending}
                disabled={!listQuery.data?.count}
              >
                {translate('ui.clear_3')}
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
              title: translate('ui.notes'),
              width: 240,
              ellipsis: true,
              render: (_, record: string) => remarks[record] || '-',
            },
            {
              title: translate('ui.actions_2'),
              width: 100,
              align: 'right',
              render: (_, record: string) => (
                <Popconfirm
                  title={translate('ui.confirm_removal_of_this_entry')}
                  onConfirm={() => handleRemove(record)}
                >
                  <Button size="small" type="link" danger>
                    {translate('ui.delete_3')}
                  </Button>
                </Popconfirm>
              ),
            },
          ]}
        />
      </Space>

      <Modal
        open={addOpen}
        title={translate('ui.add_3', meta.label)}
        okText={translate('ui.save_2')}
        confirmLoading={saveMutation.isPending}
        onOk={handleAdd}
        onCancel={() => setAddOpen(false)}
      >
        <Space direction="vertical" size={12} style={{ width: '100%' }}>
          <Input.TextArea
            rows={6}
            value={addText}
            onChange={(e) => setAddText(e.target.value)}
            placeholder={translate('ui.each_line', meta.placeholder)}
            style={{ fontFamily: MONO_FONT }}
          />
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <span style={{ width: 42, flexShrink: 0, color: '#666' }}>
              {translate('ui.notes')}
            </span>
            <Input
              value={addRemark}
              onChange={(e) => setAddRemark(e.target.value)}
              placeholder={translate(
                'ui.optional_e_g_malicious_scan_automatic_interdiction_cause',
              )}
              maxLength={120}
            />
          </div>
        </Space>
      </Modal>

      <Modal
        open={importOpen}
        title={translate('ui.import_4', meta.label)}
        okText={translate('ui.confirm_import')}
        confirmLoading={importMutation.isPending}
        onOk={handleImportSubmit}
        onCancel={() => setImportOpen(false)}
      >
        <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
          <Radio.Group
            value={importMode}
            onChange={(e) => setImportMode(e.target.value)}
            options={[
              { value: 'append', label: translate('ui.add_to_existing_list') },
              {
                value: 'replace',
                label: translate('ui.overwrite_existing_list'),
              },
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
            placeholder={translate(
              'ui.supports_pure_text_or_json_string_arrays_for',
            )}
            style={{ fontFamily: MONO_FONT }}
          />
        </Space>
      </Modal>
    </Card>
  );
}
