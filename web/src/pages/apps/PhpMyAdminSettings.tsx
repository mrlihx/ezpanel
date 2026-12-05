import { t as translate } from '../../i18n';
import ApplicationSettingsForm from '../../components/ApplicationSettingsForm';
import { useState } from 'react';
import {
  App,
  Button,
  Descriptions,
  Form,
  Modal,
  Select,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { request } from '../../api/client';
import type { ApplicationSettingsProps } from './ApplicationSettings';

export default function PhpMyAdminSettings({
  app,
  busy,
  uninstall,
  onClose,
}: ApplicationSettingsProps) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [phpVersion, setPHPVersion] = useState<string>();
  const settings = useQuery({
    queryKey: ['phpmyadmin-settings'],
    queryFn: () =>
      request<{ phpVersion: string; versions: string[] }>(
        '/api/phpmyadmin/settings',
      ),
  });
  const save = useMutation({
    mutationFn: (version: string) =>
      request('/api/phpmyadmin/settings', {
        method: 'PUT',
        data: { phpVersion: version },
      }),
    onSuccess: async () => {
      setPHPVersion(undefined);
      await Promise.all([
        client.invalidateQueries({ queryKey: ['phpmyadmin-settings'] }),
        client.invalidateQueries({ queryKey: ['phpmyadmin-status'] }),
      ]);
      void message.success(translate('ui.php_version_saved_and_effective'));
    },
  });
  const state = useQuery({
    queryKey: ['phpmyadmin-status'],
    queryFn: () =>
      request<{ phpAvailable: boolean; reason: string }>(
        '/api/phpmyadmin/status',
      ),
  });
  const selected = phpVersion ?? settings.data?.phpVersion ?? '';
  const options: { label: string; value: string; disabled?: boolean }[] = [
    { label: translate('ui.autoselect'), value: '' },
    ...(settings.data?.versions ?? []).map((version) => ({
      label: `PHP ${version}`,
      value: version,
    })),
  ];
  if (selected && !settings.data?.versions.includes(selected)) {
    options.push({
      label: translate('ui.php_not_available', selected),
      value: selected,
      disabled: true,
    });
  }
  return (
    <Modal
      open
      centered
      title={translate('ui.phpmyadmin_settings')}
      width={600}
      onCancel={onClose}
      footer={null}
      maskClosable={false}
    >
      <div className="app-settings-stack" style={{ paddingTop: 6 }}>
        <div className="app-settings-section">
          <div className="app-settings-section-title">
            {translate('ui.basic_information')}
          </div>
          <Descriptions
            size="small"
            column={1}
            items={[
              {
                key: 'version',
                label: translate('ui.current_version'),
                children: app.version,
              },
              {
                key: 'php',
                label: translate('ui.php_environment'),
                children: state.data
                  ? state.data.phpAvailable
                    ? translate('ui.available')
                    : state.data.reason
                  : state.error?.message || translate('ui.reading_3'),
              },
              {
                key: 'entry',
                label: translate('ui.access_entrance'),
                children: (
                  <Link to="/databases/mysql" onClick={onClose}>
                    {translate('ui.database_management')}
                  </Link>
                ),
              },
            ]}
          />
        </div>
        <div className="app-settings-section">
          <div className="app-settings-section-title">
            {translate('ui.runtimes')}
          </div>
          <ApplicationSettingsForm onFinish={() => save.mutate(selected)}>
            <Form.Item
              label={translate('ui.php_version')}
              validateStatus={settings.isError ? 'error' : undefined}
              help={settings.error?.message}
              extra={translate('ui.shows_only_the_php_version_that_has_been')}
            >
              <Select
                aria-label={translate('ui.php_version_2')}
                value={selected}
                options={options}
                onChange={setPHPVersion}
                loading={settings.isPending}
                disabled={busy || save.isPending || !settings.data}
              />
            </Form.Item>
            <Form.Item
              className="application-settings-actions"
              style={{ marginBottom: 0 }}
            >
              <Button
                type="primary"
                htmlType="submit"
                loading={save.isPending}
                disabled={
                  busy ||
                  !settings.data ||
                  selected === settings.data.phpVersion
                }
              >
                {translate('ui.save_settings')}
              </Button>
            </Form.Item>
          </ApplicationSettingsForm>
          <Typography.Text type="secondary">
            {translate('ui.click_manage_to_log_in_automatically_on_the')}
          </Typography.Text>
        </div>
        <div className="app-settings-section app-settings-danger">
          <div className="app-settings-row">
            <div className="app-settings-row-info">
              <span className="app-settings-row-title">
                {translate('ui.uninstall_app')}
              </span>
              <Typography.Text type="secondary">
                {translate(
                  'ui.the_phpmyadmin_management_portal_will_be_removed_after',
                )}
              </Typography.Text>
            </div>
            <Button
              danger
              disabled={busy || !app.uninstallable}
              onClick={uninstall}
            >
              {translate('ui.uninstall_app')}
            </Button>
          </div>
        </div>
      </div>
    </Modal>
  );
}
