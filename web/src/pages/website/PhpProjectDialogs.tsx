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

export function PhpAddModal({
  pending,
  error,
  onClose,
  onCreate,
}: AddProjectProps) {
  const [form] = Form.useForm<SiteFormValues>();
  return (
    <Modal
      title={translate('ui.add_php_project')}
      open
      width={LAYOUT.databaseModalWidth}
      centered
      styles={addProjectStyles}
      onCancel={() => {
        if (!pending) onClose();
      }}
      onOk={() => form.submit()}
      okText={translate('ui.create_site')}
      confirmLoading={pending}
      closable={!pending}
      cancelButtonProps={{ disabled: pending }}
    >
      {error}
      <SiteForm projectType="php" form={form} onFinish={onCreate} />
    </Modal>
  );
}

export function PhpSettingsModal(props: ProjectSettingsProps) {
  const dialog = useSettingsDialog(props, translate('ui.php_project_settings'));
  const sections = [
    'domains',
    'directory',
    'php',
    'proxy',
    'ssl',
    'rewrite',
    'redirect',
    'extras',
    'traffic-limit',
    'hotlink',
    'logs',
    'config',
    'snapshots',
    'clone',
  ].map((key) => ({ key }));
  return (
    <Modal {...dialog.modalProps}>
      <SiteSettingsContent {...props} {...dialog.content} sections={sections} />
    </Modal>
  );
}
