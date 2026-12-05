import { t as translate } from '../../i18n';
import { lazy, Suspense, useState } from 'react';
import {
  Alert,
  App,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Skeleton,
  Switch,
  Typography,
} from 'antd';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import {
  saveSupervisorProgram,
  type SupervisorProgram,
  type SupervisorValues,
} from '../../api/supervisor';
import HostToolDirectory from './HostToolDirectory';

const CodeEditor = lazy(() => import('../../components/CodeEditor'));

export default function SupervisorProgramEditor({
  program,
  users,
  raw,
  onClose,
}: {
  program?: SupervisorProgram;
  users: string[];
  raw: boolean;
  onClose: () => void;
}) {
  const { modal, message } = App.useApp();
  const client = useQueryClient();
  const [form] = Form.useForm<SupervisorValues & { name: string }>();
  const [content, setContent] = useState(program?.content ?? '');
  const [touched, setTouched] = useState(false);
  const save = useMutation({
    mutationFn: saveSupervisorProgram,
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ['supervisor-programs'] });
      void client.invalidateQueries({
        queryKey: ['application-log-sources', 'supervisor'],
      });
      message.success(translate('ui.process_configuration_saved_and_applied'));
      onClose();
    },
  });
  const dirty = raw ? content !== program?.content : touched;
  const close = () => {
    if (save.isPending) return;
    if (dirty)
      modal.confirm({ title: translate('ui.unsaved_changes'), onOk: onClose });
    else onClose();
  };
  const submit = (values?: SupervisorValues & { name: string }) => {
    const apply = () =>
      save.mutateAsync(
        raw
          ? { name: program!.name, revision: program!.revision, content }
          : { name: values!.name, revision: program?.revision, values },
      );
    if (
      program?.processes.some((row) =>
        ['RUNNING', 'STARTING', 'BACKOFF'].includes(row.state),
      )
    ) {
      modal.confirm({
        title: translate('ui.save_and_apply_process_configurations'),
        content: translate(
          'ui.when_the_configuration_changes_the_current_process_group',
        ),
        onOk: apply,
      });
    } else void apply();
  };
  return (
    <Modal
      open
      centered
      title={
        raw
          ? translate('ui.profile_2', program!.name)
          : program
            ? translate('ui.amendment_process', program.name)
            : translate('ui.add_daemon')
      }
      width={raw ? 900 : 720}
      onCancel={close}
      maskClosable={false}
      destroyOnHidden
      confirmLoading={save.isPending}
      okText={translate('ui.save_and_apply')}
      cancelButtonProps={{ disabled: save.isPending }}
      okButtonProps={{ disabled: raw && !dirty }}
      onOk={() => (raw ? submit() : form.submit())}
    >
      {raw ? (
        <>
          <Typography.Paragraph code copyable>
            {program!.path}
          </Typography.Paragraph>
          <Alert
            type="info"
            showIcon
            message={translate(
              'ui.edits_the_configuration_section_of_the_current_process',
            )}
            style={{ marginBottom: 12 }}
          />
          <div style={{ height: 'min(54dvh, 480px)', minHeight: 280 }}>
            <Suspense fallback={<Skeleton active />}>
              <CodeEditor
                path={`${program!.path}#${program!.name}`}
                value={content}
                onChange={setContent}
              />
            </Suspense>
          </div>
        </>
      ) : (
        <ApplicationSettingsForm
          form={form}
          onValuesChange={() => setTouched(true)}
          initialValues={
            program ?? {
              user: 'root',
              numprocs: 1,
              priority: 999,
              autostart: true,
              autorestart: 'unexpected',
              remark: '',
              directory: '',
              command: '',
            }
          }
          onFinish={submit}
          disabled={save.isPending}
        >
          <Form.Item
            name="name"
            label={translate('ui.name')}
            rules={[
              { required: true },
              {
                pattern: /^[A-Za-z0-9_-]{1,80}$/,
                message: translate(
                  'ui.enter_letters_numbers_underlineds_or_short_lines_up',
                ),
              },
            ]}
          >
            <Input
              disabled={!!program}
              placeholder={translate('ui.like_what')}
            />
          </Form.Item>
          <Form.Item
            name="user"
            label={translate('ui.start_user')}
            rules={[{ required: true }]}
          >
            <Select
              showSearch
              options={users.map((value) => ({ value, label: value }))}
            />
          </Form.Item>
          <Form.Item
            name="directory"
            label={translate('ui.run_directory')}
            rules={[{ required: true }]}
          >
            <HostToolDirectory />
          </Form.Item>
          <Form.Item
            name="command"
            label={translate('ui.start_command')}
            rules={[{ required: true, whitespace: true }]}
            extra={translate('ui.run_the_process_in_the_foreground_and_use')}
          >
            <Input placeholder="/usr/bin/python3 /www/worker/main.py" />
          </Form.Item>
          <Form.Item
            name="numprocs"
            label={translate('ui.number_of_processes')}
            rules={[{ required: true }]}
          >
            <InputNumber min={1} max={100} precision={0} />
          </Form.Item>
          <Form.Item
            name="priority"
            label={translate('ui.priority')}
            rules={[{ required: true }]}
          >
            <InputNumber min={0} max={9999} precision={0} />
          </Form.Item>
          <Form.Item
            name="autostart"
            label={translate('ui.autostart')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
          <Form.Item
            name="autorestart"
            label={translate('ui.autostart_2')}
            rules={[{ required: true }]}
          >
            <Select
              options={[
                {
                  value: 'unexpected',
                  label: translate('ui.restart_on_abnormal_exit'),
                },
                {
                  value: 'true',
                  label: translate('ui.restart_always_after_exit'),
                },
                { value: 'false', label: translate('ui.close_2') },
              ]}
            />
          </Form.Item>
          <Form.Item name="remark" label={translate('ui.notes')}>
            <Input maxLength={500} />
          </Form.Item>
        </ApplicationSettingsForm>
      )}
    </Modal>
  );
}
