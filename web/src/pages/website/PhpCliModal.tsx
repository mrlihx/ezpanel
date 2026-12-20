import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Button,
  Modal,
  Select,
  Space,
  Spin,
  Tag,
  Typography,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import ApplicationInstallGuide from '../../components/ApplicationInstallGuide';
import { phpCLI, setDefaultPHPCLI } from '../../api/php';

export default function PhpCliModal({ onClose }: { onClose: () => void }) {
  const { message } = App.useApp();
  const navigate = useNavigate();
  const client = useQueryClient();
  const [cliId, setCliId] = useState<string>();
  const [saving, setSaving] = useState(false);

  const cli = useQuery({
    queryKey: ['php-cli'],
    queryFn: phpCLI,
  });

  const cliValue = cliId ?? cli.data?.defaultId ?? undefined;

  async function handleSaveCLI() {
    if (!cliValue) return;
    setSaving(true);
    try {
      const next = await setDefaultPHPCLI(cliValue);
      client.setQueryData(['php-cli'], next);
      const picked = next.installed.find((item) => item.id === cliValue);
      void message.success(
        translate(
          'ui.the_system_default_php_cli_has_been_switched',
          picked ? `PHP-${picked.branch}` : cliValue,
        ),
      );
      onClose();
    } finally {
      setSaving(false);
    }
  }

  return (
    <Modal
      open
      centered
      title={translate('ui.php_command_line_version')}
      width={560}
      footer={null}
      maskClosable={false}
      onCancel={onClose}
      destroyOnHidden
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Alert
          type="info"
          showIcon
          message={translate('ui.sets_the_version_of_php_that_the_host')}
          description={translate('ui.when_running_a_php_command_in_a_terminal')}
        />
        {cli.isPending ? (
          <Spin />
        ) : cli.isError ? (
          <Alert
            type="error"
            showIcon
            message={cli.error.message}
            action={
              <Button onClick={() => void cli.refetch()}>
                {translate('ui.retest')}
              </Button>
            }
          />
        ) : !cli.data.installed.length ? (
          <ApplicationInstallGuide
            name="PHP"
            install={() => void navigate('/apps/web')}
            onDetect={() => void cli.refetch()}
          />
        ) : (
          <>
            <Space align="center" wrap>
              <Typography.Text>
                {translate('ui.default_cli_version')}
              </Typography.Text>
              <Select
                style={{ width: 280, maxWidth: '100%' }}
                value={cliValue}
                onChange={setCliId}
                options={cli.data.installed.map((item) => ({
                  value: item.id,
                  label: `PHP-${item.branch}${item.version ? ` (${item.version})` : ''} · ${item.command}`,
                }))}
              />
            </Space>
            <Space size={[6, 6]} wrap>
              <Typography.Text type="secondary">
                {translate('ui.independent_commands_installed')}
              </Typography.Text>
              {cli.data.installed.map((item) => (
                <Tag
                  key={item.id}
                  color={item.id === cli.data.defaultId ? 'blue' : 'default'}
                >
                  {item.command}
                  {item.id === cli.data.defaultId
                    ? translate('ui.default_2')
                    : ''}
                </Tag>
              ))}
            </Space>
            <Button
              type="primary"
              loading={saving}
              disabled={!cliValue}
              onClick={() => void handleSaveCLI().catch(() => undefined)}
            >
              {translate('ui.save_2')}
            </Button>
          </>
        )}
      </Space>
    </Modal>
  );
}
