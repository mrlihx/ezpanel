import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Alert,
  App,
  Badge,
  Button,
  Card,
  Checkbox,
  Flex,
  Form,
  Input,
  InputNumber,
  List,
  Modal,
  Progress,
  Segmented,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
  theme,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import {
  Clock,
  FolderOpen,
  HardDrive,
  RefreshCw,
  Search,
  ShieldAlert,
  ShieldCheck,
  Trash2,
} from 'lucide-react';
import type { UseQueryResult } from '@tanstack/react-query';
import {
  runCleanup,
  saveCleanupSchedule,
  scanLargeFiles,
  type CleanupItem,
  type CleanupScanResult,
  type CleanupSchedule,
  type LargeFileItem,
} from '../../api/toolbox';
import { MONO_FONT, SPACING } from '../../styles/tokens';

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let idx = 0;
  let value = bytes;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx += 1;
  }
  const digits = idx === 0 ? 0 : idx === 1 ? 1 : 2;
  return `${value.toFixed(digits)} ${units[idx]}`;
}

function formatTime(iso?: string): string {
  if (!iso) return '--';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString('zh-CN', { hour12: false });
}

const WEEKDAY_OPTIONS = [
  { value: -1, label: '每天' },
  { value: 0, label: '每周日' },
  { value: 1, label: '每周一' },
  { value: 2, label: '每周二' },
  { value: 3, label: '每周三' },
  { value: 4, label: '每周四' },
  { value: 5, label: '每周五' },
  { value: 6, label: '每周六' },
  { value: 101, label: '每月 1 日' },
];

const RETENTION_OPTIONS = [
  { value: 7, label: '保留最近 7 天' },
  { value: 14, label: '保留最近 14 天' },
  { value: 30, label: '保留最近 30 天' },
];

const QUICK_DIRS = ['/', '/www', '/var', '/opt'];

export default function ToolCleanupPanel({
  cleanup,
  retentionDays,
  onRetentionChange,
  onStartTask,
}: {
  cleanup: UseQueryResult<CleanupScanResult>;
  retentionDays: number;
  onRetentionChange: (days: number) => void;
  onStartTask: (taskId: string) => void;
}) {
  const { message } = App.useApp();
  const { token } = theme.useToken();
  const navigate = useNavigate();

  const [viewMode, setViewMode] = useState<'cleanup' | 'large'>('cleanup');
  const [selectedOverride, setSelectedOverride] = useState<string[] | null>(
    null,
  );
  const [inspectItem, setInspectItem] = useState<CleanupItem | null>(null);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [submitting, setSubmitting] = useState(false);

  // Schedule modal state
  const [scheduleOpen, setScheduleOpen] = useState(false);
  const [savingSchedule, setSavingSchedule] = useState(false);
  const [scheduleForm] = Form.useForm<CleanupSchedule>();

  // Large files scanner state
  const [largeRoot, setLargeRoot] = useState('/');
  const [minSizeMB, setMinSizeMB] = useState(100);
  const [largeLoading, setLargeLoading] = useState(false);
  const [largeList, setLargeList] = useState<LargeFileItem[]>([]);
  const [largeTruncated, setLargeTruncated] = useState(false);
  const [largeScanned, setLargeScanned] = useState(false);

  const data = cleanup.data;
  const items = useMemo(() => data?.items ?? [], [data?.items]);
  const safeItems = useMemo(
    () => items.filter((item) => item.group === 'safe'),
    [items],
  );
  const largeItems = useMemo(
    () => items.filter((item) => item.group === 'large'),
    [items],
  );

  const defaultSelectedIds = useMemo(
    () =>
      items
        .filter((item) => item.defaultChecked && item.available)
        .map((item) => item.id),
    [items],
  );

  const selectedIds = selectedOverride ?? defaultSelectedIds;

  const selectedItems = useMemo(
    () =>
      items.filter((item) => item.available && selectedIds.includes(item.id)),
    [items, selectedIds],
  );

  const selectedBytes = useMemo(
    () => selectedItems.reduce((sum, item) => sum + item.sizeBytes, 0),
    [selectedItems],
  );

  const hasHighRiskSelected = useMemo(
    () => selectedItems.some((item) => item.risk === 'high'),
    [selectedItems],
  );

  function toggleItem(id: string, checked: boolean) {
    const next = new Set(selectedIds);
    if (checked) next.add(id);
    else next.delete(id);
    setSelectedOverride(Array.from(next));
  }

  function selectAllSafe() {
    setSelectedOverride(
      safeItems.filter((item) => item.available).map((item) => item.id),
    );
  }

  function clearSelection() {
    setSelectedOverride([]);
  }

  async function handleConfirmCleanup() {
    if (selectedItems.length === 0) return;
    setSubmitting(true);
    try {
      const res = await runCleanup({
        itemIds: selectedItems.map((item) => item.id),
        retentionDays,
      });
      setConfirmOpen(false);
      onStartTask(res.taskId);
    } finally {
      setSubmitting(false);
    }
  }

  function openScheduleModal() {
    const current = data?.schedule ?? {
      enabled: false,
      weekday: 0,
      hour: 3,
      minute: 0,
      retentionDays: 7,
      itemIds: safeItems.map((item) => item.id),
    };
    scheduleForm.setFieldsValue(current);
    setScheduleOpen(true);
  }

  async function handleSaveSchedule() {
    const values = await scheduleForm.validateFields();
    setSavingSchedule(true);
    try {
      await saveCleanupSchedule(values);
      message.success('定时清理策略已保存');
      setScheduleOpen(false);
      await cleanup.refetch();
    } finally {
      setSavingSchedule(false);
    }
  }

  async function handleScanLargeFiles() {
    setLargeLoading(true);
    try {
      const res = await scanLargeFiles({
        root: largeRoot.trim() || '/',
        minSizeMB,
        limit: 50,
      });
      setLargeList(res.list ?? []);
      setLargeTruncated(Boolean(res.truncated));
      setLargeScanned(true);
    } finally {
      setLargeLoading(false);
    }
  }

  function renderRiskTag(risk: CleanupItem['risk']) {
    if (risk === 'safe') {
      return <Tag color="success">安全</Tag>;
    }
    if (risk === 'high') {
      return <Tag color="error">高风险</Tag>;
    }
    return <Tag color="warning">注意</Tag>;
  }

  function renderCleanupRow(item: CleanupItem) {
    const checked = item.available && selectedIds.includes(item.id);
    return (
      <div
        key={item.id}
        style={{
          padding: '12px 16px',
          borderBottom: `1px solid ${token.colorBorderSecondary}`,
          opacity: item.available ? 1 : 0.55,
        }}
      >
        <Flex align="flex-start" justify="space-between" gap={SPACING.md}>
          <Flex align="flex-start" gap={12} style={{ minWidth: 0, flex: 1 }}>
            <Checkbox
              checked={checked}
              disabled={!item.available}
              onChange={(e) => toggleItem(item.id, e.target.checked)}
              style={{ marginTop: 2 }}
            />
            <div style={{ minWidth: 0, flex: 1 }}>
              <Flex align="center" gap={8} wrap="wrap">
                <Typography.Text strong>{item.title}</Typography.Text>
                {renderRiskTag(item.risk)}
                {!item.available && <Tag>未检测到</Tag>}
                {item.itemCount > 0 && (
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {item.itemCount} 项
                  </Typography.Text>
                )}
              </Flex>
              <Typography.Text
                type="secondary"
                style={{ display: 'block', fontSize: 12.5, marginTop: 2 }}
              >
                {item.description}
              </Typography.Text>
              {item.warning && (
                <Typography.Text
                  type="danger"
                  style={{ display: 'block', fontSize: 12, marginTop: 4 }}
                >
                  {item.warning}
                </Typography.Text>
              )}
            </div>
          </Flex>
          <Flex align="center" gap={12} style={{ flexShrink: 0 }}>
            <Typography.Text
              strong
              style={{
                fontVariantNumeric: 'tabular-nums',
                minWidth: 84,
                textAlign: 'right',
              }}
            >
              {formatBytes(item.sizeBytes)}
            </Typography.Text>
            <Button
              size="small"
              type="link"
              disabled={!item.paths?.length}
              onClick={() => setInspectItem(item)}
            >
              查看路径
            </Button>
          </Flex>
        </Flex>
      </div>
    );
  }

  const largeColumns: ColumnsType<LargeFileItem> = [
    {
      title: '文件路径',
      dataIndex: 'path',
      key: 'path',
      render: (value: string, record) => (
        <div style={{ minWidth: 0 }}>
          <Typography.Text strong>{record.name}</Typography.Text>
          <div>
            <Typography.Text
              type="secondary"
              copyable={{ text: value }}
              style={{
                fontSize: 12,
                fontFamily: MONO_FONT,
                wordBreak: 'break-all',
              }}
            >
              {value}
            </Typography.Text>
          </div>
        </div>
      ),
    },
    {
      title: '大小',
      dataIndex: 'sizeBytes',
      key: 'sizeBytes',
      width: 120,
      align: 'right',
      render: (value: number) => (
        <Typography.Text strong style={{ fontVariantNumeric: 'tabular-nums' }}>
          {formatBytes(value)}
        </Typography.Text>
      ),
    },
    {
      title: '修改时间',
      dataIndex: 'modTime',
      key: 'modTime',
      width: 175,
      render: (value: string) => (
        <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
          {formatTime(value)}
        </Typography.Text>
      ),
    },
    {
      title: '操作',
      key: 'action',
      width: 110,
      align: 'right',
      render: (_, record) => (
        <Button
          size="small"
          type="link"
          icon={<FolderOpen size={14} />}
          onClick={() =>
            navigate(`/files?path=${encodeURIComponent(record.dir)}`)
          }
        >
          前往目录
        </Button>
      ),
    },
  ];

  const diskPercent = Math.round(data?.disk.usedPercent ?? 0);
  const diskStrokeColor =
    diskPercent >= 85
      ? token.colorError
      : diskPercent >= 70
        ? token.colorWarning
        : token.colorPrimary;

  return (
    <Space direction="vertical" size={SPACING.lg} style={{ width: '100%' }}>
      {/* 顶部汇总条 */}
      <Card size="small">
        <Flex
          justify="space-between"
          align="center"
          wrap="wrap"
          gap={SPACING.lg}
        >
          <Flex align="center" gap={SPACING.lg} wrap="wrap" style={{ flex: 1 }}>
            <div style={{ minWidth: 240, maxWidth: 340, flex: '1 1 240px' }}>
              <Flex
                justify="space-between"
                align="center"
                style={{ marginBottom: 4 }}
              >
                <Flex align="center" gap={6}>
                  <HardDrive size={15} />
                  <Typography.Text strong>根磁盘 /</Typography.Text>
                </Flex>
                <Typography.Text
                  type="secondary"
                  style={{ fontSize: 12.5, fontVariantNumeric: 'tabular-nums' }}
                >
                  {formatBytes(data?.disk.used ?? 0)} /{' '}
                  {formatBytes(data?.disk.total ?? 0)}（可用{' '}
                  {formatBytes(data?.disk.available ?? 0)}）
                </Typography.Text>
              </Flex>
              <Progress
                percent={diskPercent}
                strokeColor={diskStrokeColor}
                size="small"
              />
            </div>

            <div
              style={{
                borderLeft: `1px solid ${token.colorBorderSecondary}`,
                paddingLeft: SPACING.lg,
              }}
            >
              <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                预计可释放空间
              </Typography.Text>
              <div>
                <Typography.Text
                  strong
                  style={{
                    fontSize: 22,
                    fontVariantNumeric: 'tabular-nums',
                    color: token.colorPrimary,
                  }}
                >
                  {formatBytes(data?.totalReclaimable ?? 0)}
                </Typography.Text>
              </div>
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                已选 {selectedItems.length} 项 · 预计释放{' '}
                {formatBytes(selectedBytes)}
              </Typography.Text>
            </div>
          </Flex>

          <Space wrap>
            <Button icon={<Clock size={14} />} onClick={openScheduleModal}>
              <Badge
                status={data?.schedule.enabled ? 'success' : 'default'}
                text={
                  data?.schedule.enabled ? '定时清理（已开启）' : '定时清理'
                }
              />
            </Button>
            <Button
              icon={<RefreshCw size={14} />}
              loading={cleanup.isFetching}
              onClick={() => void cleanup.refetch()}
            >
              重新扫描
            </Button>
            <Button
              type="primary"
              icon={<Trash2 size={14} />}
              disabled={selectedItems.length === 0 || viewMode !== 'cleanup'}
              onClick={() => setConfirmOpen(true)}
            >
              清理已选
            </Button>
          </Space>
        </Flex>
      </Card>

      {/* 视图切换 + 工具栏 */}
      <Flex justify="space-between" align="center" wrap="wrap" gap={SPACING.md}>
        <Segmented
          value={viewMode}
          onChange={(val) => setViewMode(val as 'cleanup' | 'large')}
          options={[
            { label: '磁盘清理', value: 'cleanup' },
            { label: '大文件排查', value: 'large' },
          ]}
        />
        {viewMode === 'cleanup' && (
          <Space wrap>
            <Select
              size="small"
              value={retentionDays}
              options={RETENTION_OPTIONS}
              onChange={onRetentionChange}
              style={{ width: 140 }}
            />
            <Button size="small" onClick={selectAllSafe}>
              全选安全项
            </Button>
            <Button size="small" onClick={clearSelection}>
              清空选择
            </Button>
          </Space>
        )}
      </Flex>

      {viewMode === 'cleanup' ? (
        <Space direction="vertical" size={SPACING.lg} style={{ width: '100%' }}>
          {/* 安全清理项 */}
          <Card
            size="small"
            styles={{ body: { padding: 0 } }}
            title={
              <Flex align="center" gap={8}>
                <ShieldCheck size={16} color={token.colorSuccess} />
                <span>安全清理项（推荐，默认勾选）</span>
                <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                  可释放 {formatBytes(data?.safeReclaimable ?? 0)}
                </Typography.Text>
              </Flex>
            }
          >
            {safeItems.map(renderCleanupRow)}
          </Card>

          {/* 空间大户 */}
          <Card
            size="small"
            styles={{ body: { padding: 0 } }}
            title={
              <Flex align="center" gap={8}>
                <ShieldAlert size={16} color={token.colorWarning} />
                <span>空间大户（按需勾选，默认不选）</span>
              </Flex>
            }
          >
            {largeItems.map(renderCleanupRow)}
          </Card>
        </Space>
      ) : (
        /* 大文件排查视图 */
        <Card size="small">
          <Space
            direction="vertical"
            size={SPACING.md}
            style={{ width: '100%' }}
          >
            <Flex
              align="center"
              justify="space-between"
              wrap="wrap"
              gap={SPACING.sm}
            >
              <Space wrap>
                <Input
                  value={largeRoot}
                  onChange={(e) => setLargeRoot(e.target.value)}
                  placeholder="扫描目录，如 / 或 /www"
                  style={{ width: 240, fontFamily: MONO_FONT }}
                  onPressEnter={() => void handleScanLargeFiles()}
                />
                <Select
                  value={minSizeMB}
                  onChange={setMinSizeMB}
                  style={{ width: 130 }}
                  options={[
                    { value: 50, label: '≥ 50 MB' },
                    { value: 100, label: '≥ 100 MB' },
                    { value: 500, label: '≥ 500 MB' },
                    { value: 1024, label: '≥ 1 GB' },
                  ]}
                />
                <Button
                  type="primary"
                  icon={<Search size={14} />}
                  loading={largeLoading}
                  onClick={() => void handleScanLargeFiles()}
                >
                  开始扫描
                </Button>
              </Space>
              <Space size={4} wrap>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  快捷目录：
                </Typography.Text>
                {QUICK_DIRS.map((dir) => (
                  <Tag
                    key={dir}
                    style={{ cursor: 'pointer', fontFamily: MONO_FONT }}
                    color={largeRoot === dir ? 'processing' : undefined}
                    onClick={() => setLargeRoot(dir)}
                  >
                    {dir}
                  </Tag>
                ))}
              </Space>
            </Flex>

            {largeTruncated && (
              <Alert
                type="info"
                showIcon
                message="扫描达到 20 秒保护上限，以下展示当前已发现体积最大的前 50 个文件。建议缩小扫描目录以获得更精确结果。"
              />
            )}

            <Table
              rowKey="path"
              size="small"
              loading={largeLoading}
              columns={largeColumns}
              dataSource={largeList}
              pagination={{ pageSize: 20, showSizeChanger: false }}
              locale={{
                emptyText: largeScanned
                  ? `在 ${largeRoot} 下未发现大于 ${minSizeMB} MB 的文件`
                  : '选择目录与大小阈值后点击「开始扫描」，仅做只读排查，不会自动删除文件',
              }}
            />
          </Space>
        </Card>
      )}

      {/* 路径详情预览弹窗 */}
      <Modal
        open={!!inspectItem}
        title={inspectItem ? `${inspectItem.title} — 涉及路径与操作` : ''}
        footer={<Button onClick={() => setInspectItem(null)}>关闭</Button>}
        onCancel={() => setInspectItem(null)}
      >
        {inspectItem && (
          <Space
            direction="vertical"
            size={SPACING.md}
            style={{ width: '100%' }}
          >
            <Typography.Text type="secondary">
              {inspectItem.description}
            </Typography.Text>
            <List
              size="small"
              bordered
              dataSource={inspectItem.paths}
              renderItem={(p) => (
                <List.Item>
                  <Typography.Text
                    copyable
                    style={{ fontFamily: MONO_FONT, fontSize: 12.5 }}
                  >
                    {p}
                  </Typography.Text>
                </List.Item>
              )}
            />
            {(inspectItem.id === 'site_php_logs' ||
              inspectItem.id === 'panel_plugin_logs' ||
              inspectItem.id === 'waf_logs') && (
              <Alert
                type="info"
                showIcon
                message="活跃日志文件采用安全截断（Truncate）方式释放空间，不会删除正在写入的文件句柄，无需重启站点或服务。"
              />
            )}
          </Space>
        )}
      </Modal>

      {/* 二次确认清理弹窗 */}
      <Modal
        open={confirmOpen}
        title="确认执行磁盘清理"
        okText="开始清理"
        okButtonProps={{
          danger: hasHighRiskSelected,
          loading: submitting,
        }}
        cancelText="取消"
        onOk={() => void handleConfirmCleanup()}
        onCancel={() => setConfirmOpen(false)}
      >
        <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
          {hasHighRiskSelected && (
            <Alert
              type="error"
              showIcon
              message="已勾选高风险清理项（如 Docker 未使用数据卷），清理后数据不可恢复，请务必确认！"
            />
          )}
          <Typography.Text>
            即将清理以下{' '}
            <Typography.Text strong>{selectedItems.length}</Typography.Text>{' '}
            项内容，预计可释放空间{' '}
            <Typography.Text strong>
              {formatBytes(selectedBytes)}
            </Typography.Text>
            ：
          </Typography.Text>
          <List
            size="small"
            bordered
            dataSource={selectedItems}
            renderItem={(item) => (
              <List.Item>
                <Flex justify="space-between" style={{ width: '100%' }}>
                  <Space size={6}>
                    <span>{item.title}</span>
                    {renderRiskTag(item.risk)}
                  </Space>
                  <Typography.Text
                    type="secondary"
                    style={{ fontVariantNumeric: 'tabular-nums' }}
                  >
                    {formatBytes(item.sizeBytes)}
                  </Typography.Text>
                </Flex>
              </List.Item>
            )}
          />
        </Space>
      </Modal>

      {/* 定时清理配置弹窗 */}
      <Modal
        open={scheduleOpen}
        title="定时自动清理设置"
        okText="保存策略"
        confirmLoading={savingSchedule}
        onOk={() => void handleSaveSchedule()}
        onCancel={() => setScheduleOpen(false)}
      >
        <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message="为保障生产数据安全，定时自动清理仅允许勾选「安全清理项」，不会自动清理 Docker 数据卷或业务日志。"
          />
          <Form form={scheduleForm} layout="vertical">
            <Form.Item
              name="enabled"
              label="启用定时自动清理"
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
            <Flex gap={SPACING.md}>
              <Form.Item
                name="weekday"
                label="执行周期"
                style={{ flex: 1 }}
                rules={[{ required: true }]}
              >
                <Select options={WEEKDAY_OPTIONS} />
              </Form.Item>
              <Form.Item
                name="hour"
                label="时 (0-23)"
                style={{ width: 96 }}
                rules={[{ required: true }]}
              >
                <InputNumber min={0} max={23} style={{ width: '100%' }} />
              </Form.Item>
              <Form.Item
                name="minute"
                label="分 (0-59)"
                style={{ width: 96 }}
                rules={[{ required: true }]}
              >
                <InputNumber min={0} max={59} style={{ width: '100%' }} />
              </Form.Item>
            </Flex>
            <Form.Item
              name="retentionDays"
              label="系统日志保留天数"
              rules={[{ required: true }]}
            >
              <InputNumber min={1} max={365} addonAfter="天" />
            </Form.Item>
            <Form.Item name="itemIds" label="自动清理项（仅限安全项）">
              <Checkbox.Group
                style={{ display: 'flex', flexDirection: 'column', gap: 8 }}
                options={safeItems.map((item) => ({
                  label: item.title,
                  value: item.id,
                }))}
              />
            </Form.Item>
          </Form>
          {data?.schedule.lastRunAt && (
            <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
              上次自动清理：{formatTime(data.schedule.lastRunAt)}（释放约{' '}
              {formatBytes(data.schedule.lastFreedBytes ?? 0)}）
            </Typography.Text>
          )}
        </Space>
      </Modal>
    </Space>
  );
}
