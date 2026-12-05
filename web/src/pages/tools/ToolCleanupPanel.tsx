import { t as translate } from '../../i18n';
import { language } from '../../i18n';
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
  return d.toLocaleString(language, { hour12: false });
}

const WEEKDAY_OPTIONS = [
  { value: -1, label: translate('ui.chile_2') },
  { value: 0, label: translate('ui.weekly_3') },
  { value: 1, label: translate('ui.monday_2') },
  { value: 2, label: translate('ui.every_tuesday') },
  { value: 3, label: translate('ui.every_wednesday') },
  { value: 4, label: translate('ui.every_thursday') },
  { value: 5, label: translate('ui.every_friday') },
  { value: 6, label: translate('ui.every_saturday') },
  { value: 101, label: translate('ui.1_day_per_month') },
];

const RETENTION_OPTIONS = [
  { value: 7, label: translate('ui.keep_the_latest_7_days') },
  { value: 14, label: translate('ui.keep_the_last_14_days') },
  { value: 30, label: translate('ui.keep_the_latest_30_days') },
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
      message.success(translate('ui.timed_cleanup_policy_saved'));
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
      return <Tag color="success">{translate('ui.security')}</Tag>;
    }
    if (risk === 'high') {
      return <Tag color="error">{translate('ui.high_risk')}</Tag>;
    }
    return <Tag color="warning">{translate('ui.attention')}</Tag>;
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
                {!item.available && <Tag>{translate('ui.not_detected')}</Tag>}
                {item.itemCount > 0 && (
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {item.itemCount}
                    {translate('ui.item')}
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
              {translate('ui.view_path')}
            </Button>
          </Flex>
        </Flex>
      </div>
    );
  }

  const largeColumns: ColumnsType<LargeFileItem> = [
    {
      title: translate('ui.file_path'),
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
      title: translate('ui.size'),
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
      title: translate('ui.modified'),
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
      title: translate('ui.actions_2'),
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
          {translate('ui.go_to_directory')}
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
                  <Typography.Text strong>
                    {translate('ui.root_disk')}
                  </Typography.Text>
                </Flex>
                <Typography.Text
                  type="secondary"
                  style={{ fontSize: 12.5, fontVariantNumeric: 'tabular-nums' }}
                >
                  {formatBytes(data?.disk.used ?? 0)} /{' '}
                  {formatBytes(data?.disk.total ?? 0)}
                  {translate('ui.available_2')}{' '}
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
                {translate('ui.projected_releaseable_space')}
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
                {translate('ui.selected')}
                {selectedItems.length}
                {translate('ui.item_expected_release')}{' '}
                {formatBytes(selectedBytes)}
              </Typography.Text>
            </div>
          </Flex>

          <Space wrap>
            <Button icon={<Clock size={14} />} onClick={openScheduleModal}>
              <Badge
                status={data?.schedule.enabled ? 'success' : 'default'}
                text={
                  data?.schedule.enabled
                    ? translate('ui.timed_clean_up_opened')
                    : translate('ui.timed_cleanup')
                }
              />
            </Button>
            <Button
              icon={<RefreshCw size={14} />}
              loading={cleanup.isFetching}
              onClick={() => void cleanup.refetch()}
            >
              {translate('ui.rescan')}
            </Button>
            <Button
              type="primary"
              icon={<Trash2 size={14} />}
              disabled={selectedItems.length === 0 || viewMode !== 'cleanup'}
              onClick={() => setConfirmOpen(true)}
            >
              {translate('ui.cleanup_selected')}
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
            { label: translate('ui.disk_cleanup'), value: 'cleanup' },
            { label: translate('ui.big_file_check'), value: 'large' },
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
              {translate('ui.select_all_safety_items')}
            </Button>
            <Button size="small" onClick={clearSelection}>
              {translate('ui.empty_selection')}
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
                <span>
                  {translate(
                    'ui.safety_cleaning_item_recommended_default_check',
                  )}
                </span>
                <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                  {translate('ui.releaseable')}
                  {formatBytes(data?.safeReclaimable ?? 0)}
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
                <span>
                  {translate(
                    'ui.large_space_households_tick_on_demand_default_not',
                  )}
                </span>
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
                  placeholder={translate('ui.scan_directory_e_g_or_www')}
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
                  {translate('ui.start_scanning')}
                </Button>
              </Space>
              <Space size={4} wrap>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {translate('ui.shortcut_directory')}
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
                message={translate(
                  'ui.scans_reach_the_20_second_protection_limit_the',
                )}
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
                  ? translate(
                      'ui.yes_not_found_below_mb_files',
                      largeRoot,
                      minSizeMB,
                    )
                  : translate(
                      'ui.click_start_scanning_after_choosing_the_directory_and',
                    ),
              }}
            />
          </Space>
        </Card>
      )}

      {/* 路径详情预览弹窗 */}
      <Modal
        open={!!inspectItem}
        title={
          inspectItem
            ? translate('ui.involving_paths_and_operations', inspectItem.title)
            : ''
        }
        footer={
          <Button onClick={() => setInspectItem(null)}>
            {translate('ui.close_2')}
          </Button>
        }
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
                message={translate(
                  'ui.active_log_files_release_space_using_the_truncate',
                )}
              />
            )}
          </Space>
        )}
      </Modal>

      {/* 二次确认清理弹窗 */}
      <Modal
        open={confirmOpen}
        title={translate('ui.confirm_disk_cleanup')}
        okText={translate('ui.start_cleaning_up')}
        okButtonProps={{
          danger: hasHighRiskSelected,
          loading: submitting,
        }}
        cancelText={translate('ui.cancel_2')}
        onOk={() => void handleConfirmCleanup()}
        onCancel={() => setConfirmOpen(false)}
      >
        <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
          {hasHighRiskSelected && (
            <Alert
              type="error"
              showIcon
              message={translate(
                'ui.high_risk_clean_up_items_have_been_selected',
              )}
            />
          )}
          <Typography.Text>
            {translate('ui.the_following_is_about_to_be_cleared')}{' '}
            <Typography.Text strong>{selectedItems.length}</Typography.Text>{' '}
            {translate('ui.item_space_expected_to_be_released')}{' '}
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
        title={translate('ui.time_cleanup_settings')}
        okText={translate('ui.save_policy')}
        confirmLoading={savingSchedule}
        onOk={() => void handleSaveSchedule()}
        onCancel={() => setScheduleOpen(false)}
      >
        <Space direction="vertical" size={SPACING.md} style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            message={translate(
              'ui.to_secure_production_data_regular_automatic_clean_up',
            )}
          />
          <Form form={scheduleForm} layout="vertical">
            <Form.Item
              name="enabled"
              label={translate('ui.enable_timed_automatic_cleanup')}
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
            <Flex gap={SPACING.md}>
              <Form.Item
                name="weekday"
                label={translate('ui.implementation_cycle')}
                style={{ flex: 1 }}
                rules={[{ required: true }]}
              >
                <Select options={WEEKDAY_OPTIONS} />
              </Form.Item>
              <Form.Item
                name="hour"
                label={translate('ui.hours_0_23')}
                style={{ width: 96 }}
                rules={[{ required: true }]}
              >
                <InputNumber min={0} max={23} style={{ width: '100%' }} />
              </Form.Item>
              <Form.Item
                name="minute"
                label={translate('ui.minutes_0_59')}
                style={{ width: 96 }}
                rules={[{ required: true }]}
              >
                <InputNumber min={0} max={59} style={{ width: '100%' }} />
              </Form.Item>
            </Flex>
            <Form.Item
              name="retentionDays"
              label={translate('ui.number_of_days_for_the_system_log_to')}
              rules={[{ required: true }]}
            >
              <InputNumber
                min={1}
                max={365}
                addonAfter={translate('ui.days_3')}
              />
            </Form.Item>
            <Form.Item
              name="itemIds"
              label={translate('ui.automatic_cleanup_item_security_only')}
            >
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
              {translate('ui.last_autocleaning')}
              {formatTime(data.schedule.lastRunAt)}
              {translate('ui.release_protocol')}{' '}
              {formatBytes(data.schedule.lastFreedBytes ?? 0)}）
            </Typography.Text>
          )}
        </Space>
      </Modal>
    </Space>
  );
}
