import { t as translate } from '../../i18n';
import { useState } from 'react';
import { Alert, Form, Input, Modal, Radio, Typography } from 'antd';
import {
  fileTask,
  previewTransfer,
  type TransferConflict,
  type TransferPlan,
} from '../../api/file';
import { formatSize, formatTime } from '../../utils/format';
import { LAYOUT } from '../../styles/tokens';

export type PasteConflict = TransferPlan & {
  type: 'copy' | 'move';
  conflicts: TransferConflict[];
};
export default function TransferConflictModal({
  plan,
  onClose,
  onStarted,
}: {
  plan: PasteConflict;
  onClose: () => void;
  onStarted: (taskId: string) => void;
}) {
  const [conflicts, setConflicts] = useState(plan.conflicts);
  const [index, setIndex] = useState(0);
  const [decisions, setDecisions] = useState({
    names: plan.names ?? {},
    overwrites: plan.overwrites ?? {},
  });
  const [busy, setBusy] = useState(false);
  const [form] = Form.useForm<{
    action: 'overwrite' | 'rename';
    name: string;
  }>();
  const action = Form.useWatch('action', form);
  const current = conflicts[index];
  return (
    <Modal
      open
      title={
        conflicts.length > 1
          ? translate('ui.duplicate_file_hints', index + 1, conflicts.length)
          : translate('ui.duplicate_file_hint')
      }
      width={LAYOUT.shellWidth}
      maskClosable={false}
      onCancel={onClose}
      confirmLoading={busy}
      okText={translate('ui.confirm_2')}
      onOk={async () => {
        const values = await form.validateFields();
        const next = {
          names: {
            ...decisions.names,
            [current.source]:
              values.action === 'rename' ? values.name : current.entry.name,
          },
          overwrites: {
            ...decisions.overwrites,
            [current.source]: values.action === 'overwrite',
          },
        };
        setDecisions(next);
        if (index + 1 < conflicts.length) {
          setIndex(index + 1);
          form.setFieldsValue({
            action: 'rename',
            name: conflicts[index + 1].suggestedName,
          });
          return;
        }
        setBusy(true);
        try {
          const transfer = { paths: plan.paths, dest: plan.dest, ...next };
          const preview = await previewTransfer(transfer);
          if (preview.conflicts.length) {
            setConflicts(preview.conflicts);
            setIndex(0);
            form.setFieldsValue({
              action: 'rename',
              name: preview.conflicts[0].suggestedName,
            });
            return;
          }
          const result = await fileTask(`/${plan.type}`, transfer);
          onStarted(result.taskId);
          onClose();
        } finally {
          setBusy(false);
        }
      }}
    >
      <Typography.Paragraph type="secondary">
        {translate('ui.there_are_already_in_the_destination_directory')}
        {current.entry.name}
        {translate('ui.please_choose_how_to_handle_it')}
      </Typography.Paragraph>
      <Form
        form={form}
        layout="horizontal"
        labelCol={{ flex: LAYOUT.formLabelWidth }}
        wrapperCol={{ flex: 1 }}
        colon={false}
        initialValues={{ action: 'rename', name: current.suggestedName }}
      >
        <Form.Item name="action" label={translate('ui.operation_type')}>
          <Radio.Group
            onChange={(event) =>
              form.setFieldValue(
                'name',
                event.target.value === 'overwrite'
                  ? current.entry.name
                  : current.suggestedName,
              )
            }
            options={[
              {
                label: translate('ui.overwrite_file'),
                value: 'overwrite',
                disabled: !current.canOverwrite,
              },
              { label: translate('ui.rename_file'), value: 'rename' },
            ]}
          />
        </Form.Item>
        <Form.Item
          name="name"
          label={translate('ui.file_name')}
          rules={
            action === 'overwrite'
              ? []
              : [
                  {
                    required: true,
                    message: translate('ui.please_enter_a_filename'),
                  },
                  {
                    validator: (_, value: string) =>
                      !value ||
                      ['.', '..'].includes(value) ||
                      value.includes('/') ||
                      value.includes('\\') ||
                      value.includes(String.fromCharCode(0))
                        ? Promise.reject(
                            new Error(translate('ui.enter_one_valid_filename')),
                          )
                        : Promise.resolve(),
                  },
                ]
          }
        >
          <Input disabled={action === 'overwrite'} />
        </Form.Item>
        <Form.Item label={translate('ui.size')}>
          <Typography.Text>
            {current.entry.size === null
              ? translate('ui.folders')
              : formatSize(current.entry.size)}
          </Typography.Text>
        </Form.Item>
        <Form.Item label={translate('ui.last_modified_time')}>
          <Typography.Text>{formatTime(current.entry.modTime)}</Typography.Text>
        </Form.Item>
      </Form>
      {!current.canOverwrite && (
        <Alert
          type="info"
          message={translate(
            'ui.folders_links_and_source_files_are_not_directly',
          )}
        />
      )}
      {action === 'overwrite' && (
        <Alert
          type="warning"
          message={translate(
            'ui.this_will_overwrite_the_target_file_its_current',
          )}
        />
      )}
    </Modal>
  );
}
