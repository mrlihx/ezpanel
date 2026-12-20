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

export function NodeAddModal({
  pending,
  error,
  onClose,
  onCreate,
}: AddProjectProps) {
  const [form] = Form.useForm<SiteFormValues>();
  return (
    <Modal
      title={translate('ui.add_node_js_item')}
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
      <SiteForm projectType="nodejs" form={form} onFinish={onCreate} />
    </Modal>
  );
}

export function NodeSettingsModal(props: ProjectSettingsProps) {
  const dialog = useSettingsDialog(
    props,
    translate('ui.node_js_project_settings'),
  );
  const sections = [
    { key: 'runtime' },
    { key: 'domains', label: translate('ui.domain_name_management') },
    { key: 'rewrite' },
    { key: 'ssl' },
    { key: 'redirect' },
    { key: 'extras' },
    { key: 'traffic-limit' },
    { key: 'hotlink' },
    { key: 'dependencies', label: translate('ui.module_management') },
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
