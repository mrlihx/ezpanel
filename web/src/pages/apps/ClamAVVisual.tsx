import { t as translate } from '../../i18n';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '../../api/client';
import type { TaskSummary } from '../../api/task';
import ContentSizedTable from '../../components/ContentSizedTable';
import { useMessageBox } from '../../stores/messageBox';
import { formatTime } from '../../utils/format';
import HostToolDirectory from './HostToolDirectory';

type Target = {
  id: string;
  name: string;
  path: string;
  policy: 'report' | 'quarantine';
  remark: string;
  scheduled: boolean;
};
type Config = {
  mode: 'normal' | 'quick';
  auto: boolean;
  hour: number;
  minute: number;
  targets: Target[];
};
type Visual = {
  settings: Config;
  status: { version: string; updaterRunning: boolean };
  siteRoot: string;
};
type Scan = TaskSummary & { infected?: boolean; quarantined?: number };
type Quarantine = { id: string; path: string; source: string; time: string };

const endpoint = '/api/software/clamav';
const queryKey = ['clamav-visual'];
const policyLabels = {
  report: translate('ui.report_only'),
  quarantine: translate('ui.move_to_segregation_directory'),
};
const statusLabels = {
  running: translate('ui.scaning'),
  success: translate('ui.completed_2'),
  failed: translate('ui.failed'),
  interrupted: translate('ui.interrupted'),
};

export function ClamAVSettings({ tab }: { tab: 'service' | 'scan' }) {
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const visual = useQuery({
    queryKey,
    queryFn: () => request<Visual>(`${endpoint}/visual`),
  });
  const [mode, setMode] = useState<Config['mode']>();
  const [target, setTarget] = useState<Partial<Target>>();
  const [scheduleOpen, setScheduleOpen] = useState(false);
  const [targetForm] = Form.useForm<Target>();
  const [scheduleForm] = Form.useForm<Config>();
  const save = useMutation({
    mutationFn: (data: Config) =>
      request<Visual>(`${endpoint}/visual`, { method: 'PUT', data }),
    onSuccess: (next) => {
      client.setQueryData(queryKey, next);
      void client.invalidateQueries({ queryKey: ['software-catalog'] });
      setMode(undefined);
      setTarget(undefined);
      setScheduleOpen(false);
      message.success(translate('ui.clamav_configuration_saved'));
    },
  });
  const run = useMutation({
    mutationFn: ({
      action,
      id,
    }: {
      action: 'scan' | 'signatures';
      id?: string;
    }) =>
      request<{ taskId: string }>(`${endpoint}/${action}`, {
        method: 'POST',
        params: { id },
      }),
    onSuccess: ({ taskId }) => {
      useMessageBox.getState().show(taskId);
      void client.invalidateQueries({ queryKey: ['clamav-history'] });
    },
  });
  if (visual.isLoadingError)
    return <Alert type="error" message={visual.error.message} />;
  if (!visual.data) return null;
  const { settings, status, siteRoot } = visual.data;
  if (tab === 'service') {
    return (
      <ApplicationSettingsForm>
        <Form.Item label={translate('ui.virus_repository')}>
          <Space wrap>
            <Tag color={status.version ? 'success' : 'default'}>
              {status.version || translate('ui.unmounted')}
            </Tag>
            <Typography.Text type="secondary">
              {translate('ui.automatically_update_service')}
              {status.updaterRunning
                ? translate('ui.running_2')
                : translate('ui.stopped')}
            </Typography.Text>
            <Button
              loading={run.isPending}
              onClick={() => run.mutate({ action: 'signatures' })}
            >
              {translate('ui.check_for_updates')}
            </Button>
          </Space>
        </Form.Item>
        <Form.Item
          label={translate('ui.scan_policy')}
          extra={translate('ui.the_usual_scan_is_loaded_into_a_virus')}
        >
          <Space wrap>
            <Select<Config['mode']>
              aria-label={translate('ui.scan_policy')}
              value={mode ?? settings.mode}
              onChange={setMode}
              options={[
                { value: 'normal', label: translate('ui.normal_scan') },
                { value: 'quick', label: translate('ui.quick_scan') },
              ]}
            />
            <Button
              disabled={!mode || mode === settings.mode}
              loading={save.isPending}
              onClick={() => mode && save.mutate({ ...settings, mode })}
            >
              {translate('ui.save_2')}
            </Button>
          </Space>
        </Form.Item>
      </ApplicationSettingsForm>
    );
  }
  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Space wrap>
        <Button
          type="primary"
          onClick={() =>
            setTarget({ path: siteRoot, policy: 'report', scheduled: false })
          }
        >
          {translate('ui.add_check_directory')}
        </Button>
        <Button onClick={() => setScheduleOpen(true)}>
          {translate('ui.auto_detect_configuration')}
        </Button>
        <Button
          loading={run.isPending}
          onClick={() => run.mutate({ action: 'scan' })}
        >
          {translate('ui.scan_default_site_directory')}
        </Button>
      </Space>
      <ContentSizedTable<Target>
        fillColumn="path"
        rowKey="id"
        dataSource={settings.targets}
        scroll={{ x: 'max-content' }}
        columns={[
          { title: translate('ui.name'), dataIndex: 'name' },
          { title: translate('ui.check_directory'), dataIndex: 'path' },
          {
            title: translate('ui.infection_documentation_policy'),
            render: (_, row) => policyLabels[row.policy],
          },
          { title: translate('ui.notes'), dataIndex: 'remark' },
          {
            title: translate('ui.time_scan'),
            render: (_, row) =>
              row.scheduled ? (
                <Tag color="success">{translate('ui.enable')}</Tag>
              ) : (
                translate('ui.close_2')
              ),
          },
          {
            title: translate('ui.actions_2'),
            render: (_, row) => (
              <Space>
                <Button
                  type="link"
                  size="small"
                  disabled={run.isPending}
                  onClick={() => {
                    if (row.policy === 'quarantine')
                      modal.confirm({
                        title: translate(
                          'ui.scan_and_quarantine_the_infection_file',
                          row.name,
                        ),
                        onOk: () =>
                          run.mutateAsync({ action: 'scan', id: row.id }),
                      });
                    else run.mutate({ action: 'scan', id: row.id });
                  }}
                >
                  {translate('ui.scan')}
                </Button>
                <Button type="link" size="small" onClick={() => setTarget(row)}>
                  {translate('ui.edit_3')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  danger
                  onClick={() =>
                    modal.confirm({
                      title: translate(
                        'ui.remove_the_detector_directory_configuration',
                        row.name,
                      ),
                      onOk: () =>
                        save.mutateAsync({
                          ...settings,
                          targets: settings.targets.filter(
                            (item) => item.id !== row.id,
                          ),
                        }),
                    })
                  }
                >
                  {translate('ui.delete_configuration')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
      <Modal
        title={
          target?.id
            ? translate('ui.edit_check_directory')
            : translate('ui.add_check_directory')
        }
        open={!!target}
        destroyOnHidden
        onCancel={() => setTarget(undefined)}
        onOk={() => targetForm.submit()}
        confirmLoading={save.isPending}
      >
        <ApplicationSettingsForm
          form={targetForm}

          preserve={false}
          initialValues={target}
          onFinish={(fields) => {
            const row = { ...fields, id: target?.id ?? '' };
            save.mutate({
              ...settings,
              targets: row.id
                ? settings.targets.map((item) =>
                    item.id === row.id ? row : item,
                  )
                : [...settings.targets, row],
            });
          }}
        >
          <Form.Item
            name="name"
            label={translate('ui.name')}
            rules={[{ required: true }]}
          >
            <Input maxLength={120} />
          </Form.Item>
          <Form.Item
            name="path"
            label={translate('ui.check_directory')}
            rules={[{ required: true }]}
          >
            <HostToolDirectory />
          </Form.Item>
          <Form.Item
            name="policy"
            label={translate('ui.infection_documentation_policy')}
            rules={[{ required: true }]}
          >
            <Select
              options={Object.entries(policyLabels).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
          <Form.Item name="remark" label={translate('ui.notes')}>
            <Input maxLength={500} />
          </Form.Item>
          <Form.Item
            name="scheduled"
            label={translate('ui.time_scan')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
        </ApplicationSettingsForm>
      </Modal>
      <Modal
        title={translate('ui.auto_detect_configuration')}
        open={scheduleOpen}
        destroyOnHidden
        onCancel={() => setScheduleOpen(false)}
        onOk={() => scheduleForm.submit()}
        confirmLoading={save.isPending}
      >
        <ApplicationSettingsForm
          form={scheduleForm}

          preserve={false}
          initialValues={settings}
          onFinish={(values) => save.mutate({ ...settings, ...values })}
        >
          <Form.Item
            name="auto"
            label={translate('ui.automatically_detect_switches')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
          <Form.Item
            name="hour"
            label={translate('ui.scan_hours')}
            rules={[{ required: true }]}
          >
            <InputNumber min={0} max={23} precision={0} />
          </Form.Item>
          <Form.Item
            name="minute"
            label={translate('ui.scan_minutes')}
            rules={[{ required: true }]}
            extra={translate('ui.a_time_scanned_directory_was_opened_by_daily')}
          >
            <InputNumber min={0} max={59} precision={0} />
          </Form.Item>
        </ApplicationSettingsForm>
      </Modal>
    </Space>
  );
}

export function ClamAVHistory() {
  const [page, setPage] = useState(1);
  const query = useQuery({
    queryKey: ['clamav-history', page],
    queryFn: () =>
      request<{ list: Scan[]; total: number }>(`${endpoint}/history`, {
        params: { page, page_size: 20 },
      }),
  });
  return (
    <Space direction="vertical" style={{ width: '100%' }}>
      <Button loading={query.isFetching} onClick={() => void query.refetch()}>
        {translate('ui.refresh_2')}
      </Button>
      {query.error && <Alert type="error" message={query.error.message} />}
      <ContentSizedTable<Scan>
        fillColumn="target"
        rowKey="taskId"
        dataSource={query.data?.list}
        loading={query.isPending}
        scroll={{ x: 'max-content' }}
        pagination={{
          current: page,
          pageSize: 20,
          total: query.data?.total,
          onChange: setPage,
          showSizeChanger: false,
        }}
        columns={[
          { title: translate('ui.scan_target'), dataIndex: 'target' },
          {
            title: translate('ui.start_time_2'),
            render: (_, row) => formatTime(row.startedAt),
          },
          {
            title: translate('ui.result'),
            render: (_, row) => statusLabels[row.status],
          },
          {
            title: translate('ui.i_ve_got_an_infection'),
            dataIndex: 'infected',
            render: (infected?: boolean) =>
              infected === undefined
                ? '—'
                : infected
                  ? translate('ui.yes')
                  : translate('ui.no'),
          },
          { title: translate('ui.isolated'), dataIndex: 'quarantined' },
          {
            title: translate('ui.actions_2'),
            render: (_, row) => (
              <Button
                type="link"
                size="small"
                onClick={() => useMessageBox.getState().show(row.taskId)}
              >
                {translate('ui.logs')}
              </Button>
            ),
          },
        ]}
      />
    </Space>
  );
}

export function ClamAVQuarantine() {
  const { modal, message } = App.useApp();
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState<string[]>([]);
  const query = useQuery({
    queryKey: ['clamav-quarantine', page],
    queryFn: () =>
      request<{ list: Quarantine[]; total: number }>(`${endpoint}/quarantine`, {
        params: { page, page_size: 20 },
      }),
  });
  function change(action: 'restore' | 'delete', ids: string[]) {
    modal.confirm({
      title:
        action === 'restore'
          ? translate('ui.revert_a_quarantine_file', ids.length)
          : translate('ui.delete_permanently_a_quarantine_file', ids.length),
      content:
        action === 'restore'
          ? translate('ui.the_document_will_be_moved_back_to_its')
          : undefined,
      okButtonProps: { danger: true },
      onOk: async () => {
        const { failed } = await request<{ failed: Record<string, string> }>(
          `${endpoint}/quarantine`,
          { method: 'POST', data: { action, ids } },
        );
        const errors = Object.values(failed);
        if (errors.length)
          message.error(
            translate('ui.entry_processing_failed', errors.length, errors[0]),
          );
        else message.success(translate('ui.isolation_files_processed'));
        setSelected([]);
        if (
          ids.length === query.data?.list.length &&
          !errors.length &&
          page > 1
        )
          setPage(page - 1);
        else await query.refetch();
      },
    });
  }
  return (
    <Space direction="vertical" style={{ width: '100%' }}>
      <Space wrap>
        <Button loading={query.isFetching} onClick={() => void query.refetch()}>
          {translate('ui.refresh_2')}
        </Button>
        <Button
          disabled={!selected.length}
          onClick={() => change('restore', selected)}
        >
          {translate('ui.revert_selected')}
        </Button>
        <Button
          danger
          disabled={!selected.length}
          onClick={() => change('delete', selected)}
        >
          {translate('ui.delete_selected')}
        </Button>
      </Space>
      {query.error && <Alert type="error" message={query.error.message} />}
      <ContentSizedTable<Quarantine>
        fillColumn="path"
        rowKey="id"
        loading={query.isPending}
        dataSource={query.data?.list}
        scroll={{ x: 'max-content' }}
        rowSelection={{
          selectedRowKeys: selected,
          onChange: (keys) => setSelected(keys.map(String)),
        }}
        pagination={{
          current: page,
          pageSize: 20,
          total: query.data?.total,
          onChange: (next) => {
            setPage(next);
            setSelected([]);
          },
          showSizeChanger: false,
        }}
        columns={[
          { title: translate('ui.path_to_original_file'), dataIndex: 'path' },
          { title: translate('ui.scan_directory'), dataIndex: 'source' },
          {
            title: translate('ui.isolation_time'),
            render: (_, row) => formatTime(row.time),
          },
          {
            title: translate('ui.actions_2'),
            render: (_, row) => (
              <Space>
                <Button
                  type="link"
                  size="small"
                  onClick={() => change('restore', [row.id])}
                >
                  {translate('ui.restore_3')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  danger
                  onClick={() => change('delete', [row.id])}
                >
                  {translate('ui.delete_3')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
    </Space>
  );
}
