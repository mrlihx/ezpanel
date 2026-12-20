import { t as translate } from '../../i18n';
import { Form, Modal } from 'antd';
import { LAYOUT } from '../../styles/tokens';
import SiteForm, { type SiteFormValues } from './SiteForm';
import SiteSettingsContent from './SiteSettingsContent';
import {
  addProjectStyles,
  useSettingsDialog,
  type AddProjectProps,
  type ProjectSettingsProps,
} from './projectDialogs';

export function PythonAddModal({
  pending,
  error,
  onClose,
  onCreate,
}: AddProjectProps) {
  const [form] = Form.useForm<SiteFormValues>();
  return (
    <Modal
      title={translate('ui.add_python_item')}
      open
      width={LAYOUT.databaseModalWidth}
      centered
      styles={addProjectStyles}
      onCancel={() => {
        if (!pending) onClose();
      }}
      onOk={() => form.submit()}
      okText={translate('ui.create_item_2')}
      confirmLoading={pending}
      closable={!pending}
      cancelButtonProps={{ disabled: pending }}
    >
      {error}
      <SiteForm projectType="python" form={form} onFinish={onCreate} />
    </Modal>
  );
}

export function PythonSettingsModal(props: ProjectSettingsProps) {
  const dialog = useSettingsDialog(
    props,
    translate('ui.python_project_settings'),
  );
  const launch = dialog.content.site.data?.runtimeLaunch;
  const sections = [
    { key: 'runtime' },
    { key: 'domains', label: translate('ui.domain_name_management') },
    { key: 'ssl' },
    { key: 'redirect' },
    { key: 'extras' },
    { key: 'traffic-limit' },
    { key: 'hotlink' },
    ...(launch === 'uwsgi' || launch === 'gunicorn'
      ? [
          {
            key: 'wsgi',
            label:
              launch === 'uwsgi'
                ? translate('ui.uwsgi_configuration')
                : translate('ui.gunicorn_configuration'),
          },
        ]
      : []),
    { key: 'dependencies' },
    { key: 'runtime-load' },
    { key: 'runtime-service' },
    { key: 'runtime-logs', label: translate('ui.project_log') },
    { key: 'logs', label: translate('ui.website_logs') },
    { key: 'config' },
    { key: 'snapshots' },
    { key: 'clone' },
  ];
  return (
    <Modal {...dialog.modalProps}>
      <SiteSettingsContent {...props} {...dialog.content} sections={sections} />
    </Modal>
  );
}
