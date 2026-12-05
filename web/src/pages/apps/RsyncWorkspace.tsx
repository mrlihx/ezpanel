import { t as translate } from '../../i18n';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { useState } from 'react';
import { Alert, App, Button, Form, Input, Modal, Skeleton, Space } from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  rsyncWorkspaceQuery,
  runRsyncSender,
  saveRsyncWorkspace,
  type RsyncRule,
  type RsyncSender,
} from '../../api/rsync';
import ContentSizedTable from '../../components/ContentSizedTable';
import { useMessageBox } from '../../stores/messageBox';
import RsyncSenderEditor from './RsyncSenderEditor';

export default function RsyncWorkspace({
  section,
  busy,
}: {
  section: 'send' | 'rules';
  busy: boolean;
}) {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const config = useQuery(rsyncWorkspaceQuery);
  const [sender, setSender] = useState<RsyncSender>();
  const [rule, setRule] = useState<RsyncRule>();
  const [ruleForm] = Form.useForm<RsyncRule>();
  const save = useMutation({
    mutationFn: saveRsyncWorkspace,
    onSuccess: (next) => {
      client.setQueryData(rsyncWorkspaceQuery.queryKey, next);
      setSender(undefined);
      setRule(undefined);
      message.success(translate('ui.configure_saved'));
    },
  });
  const run = useMutation({
    mutationFn: runRsyncSender,
    onSuccess: ({ taskId }) => {
      useMessageBox.getState().show(taskId);
      void client.invalidateQueries({ queryKey: ['software-tasks'] });
    },
  });
  if (config.isLoadingError)
    return <Alert type="error" message={config.error.message} />;
  if (!config.data) return <Skeleton active />;
  const data = config.data;

  if (section === 'rules') {
    return (
      <Space direction="vertical" style={{ width: '100%' }}>
        <Button
          type="primary"
          onClick={() => setRule({ id: '', name: '', patterns: '' })}
        >
          {translate('ui.add_exclusion_rule')}
        </Button>
        <ContentSizedTable<RsyncRule>
          dataSource={data.rules}
          rowKey="id"
          fillColumn="patterns"
          pagination={false}
          columns={[
            { title: translate('ui.rule_name'), dataIndex: 'name' },
            {
              title: translate('ui.exclude'),
              dataIndex: 'patterns',
              render: (value: string) => (
                <span style={{ whiteSpace: 'pre-wrap' }}>{value}</span>
              ),
            },
            {
              title: translate('ui.actions_2'),
              render: (_, row) => (
                <Space>
                  <Button type="link" size="small" onClick={() => setRule(row)}>
                    {translate('ui.edit_3')}
                  </Button>
                  <Button
                    type="link"
                    size="small"
                    danger
                    onClick={() =>
                      modal.confirm({
                        title: translate(
                          'ui.delete_the_exclusion_rule',
                          row.name,
                        ),
                        onOk: () =>
                          save.mutateAsync({
                            ...data,
                            rules: data.rules.filter(
                              (item) => item.id !== row.id,
                            ),
                          }),
                      })
                    }
                  >
                    {translate('ui.delete_3')}
                  </Button>
                </Space>
              ),
            },
          ]}
        />
        <Modal
          title={
            rule?.id
              ? translate('ui.edit_exclusion_rules')
              : translate('ui.add_exclusion_rule')
          }
          open={!!rule}
          destroyOnHidden
          onCancel={() => setRule(undefined)}
          onOk={() => ruleForm.submit()}
          confirmLoading={save.isPending}
        >
          <ApplicationSettingsForm
            form={ruleForm}

            preserve={false}
            initialValues={rule}
            onFinish={(fields) => {
              const row = { ...fields, id: rule?.id ?? '' };
              save.mutate({
                ...data,
                rules: row.id
                  ? data.rules.map((item) => (item.id === row.id ? row : item))
                  : [...data.rules, row],
              });
            }}
          >
            <Form.Item
              name="name"
              label={translate('ui.rule_name')}
              rules={[{ required: true }]}
            >
              <Input maxLength={256} />
            </Form.Item>
            <Form.Item
              name="patterns"
              label={translate('ui.exclude')}
              rules={[{ required: true }]}
              extra={translate(
                'ui.each_row_supports_the_directory_filename_and_wildcard',
              )}
            >
              <Input.TextArea
                rows={6}
                maxLength={8192}
                placeholder={'node_modules/\n*.log\n/cache/'}
              />
            </Form.Item>
          </ApplicationSettingsForm>
        </Modal>
      </Space>
    );
  }

  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Button
        type="primary"
        onClick={() =>
          setSender({
            id: '',
            name: '',
            source: '',
            destination: '',
            mode: 'incremental',
            bandwidthKb: 1024,
            schedule: 'interval',
            checkMinutes: 0,
          })
        }
      >
        {translate('ui.create_notification_task')}
      </Button>
      <ContentSizedTable<RsyncSender>
        dataSource={data.senders}
        rowKey="id"
        fillColumn={['source', 'destination']}
        pagination={false}
        scroll={{ x: 'max-content' }}
        columns={[
          { title: translate('ui.task_name'), dataIndex: 'name' },
          {
            title: translate('ui.directory_of_data_sources'),
            dataIndex: 'source',
          },
          { title: translate('ui.objective'), dataIndex: 'destination' },
          {
            title: translate('ui.synchronisation_method'),
            dataIndex: 'mode',
            render: (value) =>
              value === 'full'
                ? translate('ui.full')
                : translate('ui.incremental'),
          },
          {
            title: translate('ui.speed_limit'),
            dataIndex: 'bandwidthKb',
            render: (value: number) =>
              value ? `${value} KB/s` : translate('ui.unlimited'),
          },
          {
            title: translate('ui.sync_period'),
            render: (_, row) =>
              row.schedule === 'realtime'
                ? translate('ui.real_time_sync')
                : row.checkMinutes
                  ? translate('ui.every_min', row.checkMinutes)
                  : translate('ui.scheduled_checks_are_disabled'),
          },
          {
            title: translate('ui.exclusion_rules'),
            render: (_, row) =>
              data.rules.find((item) => item.id === row.ruleId)?.name || '—',
          },
          {
            title: translate('ui.actions_2'),
            render: (_, row) => (
              <Space>
                <Button
                  type="link"
                  size="small"
                  disabled={busy || run.isPending}
                  onClick={() =>
                    modal.confirm({
                      title: translate('ui.run_notification_task', row.name),
                      content:
                        row.mode === 'full'
                          ? translate(
                              'ui.full_synchronization_removes_the_target_end_redundant_file',
                            )
                          : translate(
                              'ui.the_same_file_will_be_updated_by_the',
                            ),
                      onOk: () => run.mutateAsync(row.id),
                    })
                  }
                >
                  {translate('ui.implementation')}
                </Button>
                <Button type="link" size="small" onClick={() => setSender(row)}>
                  {translate('ui.edit_3')}
                </Button>
                <Button
                  type="link"
                  size="small"
                  danger
                  onClick={() =>
                    modal.confirm({
                      title: translate('ui.delete_notification_task', row.name),
                      onOk: () =>
                        save.mutateAsync({
                          ...data,
                          senders: data.senders.filter(
                            (item) => item.id !== row.id,
                          ),
                        }),
                    })
                  }
                >
                  {translate('ui.delete_3')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
      {sender && (
        <RsyncSenderEditor
          key={sender.id || 'new'}
          sender={sender}
          rules={data.rules}
          saving={save.isPending}
          onClose={() => setSender(undefined)}
          onSave={(row) =>
            save.mutateAsync({
              ...data,
              senders: row.id
                ? data.senders.map((item) => (item.id === row.id ? row : item))
                : [...data.senders, row],
            })
          }
        />
      )}
    </Space>
  );
}
