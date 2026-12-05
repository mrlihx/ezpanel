import { t as translate } from '../../i18n';
import { confirmations } from '../../i18n';
import { useEffect, useState } from 'react';
import { Alert, App, Button, Form, Input, Modal, Space, Tooltip } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { request } from '../../api/client';
export default function RootPasswordModal({
  serverId,
  base,
  local = false,
  onClose,
  onSaved,
  onTask,
}: {
  serverId?: string;
  base?: string;
  local?: boolean;
  onClose: () => void;
  onSaved: () => void;
  onTask?: (id: string) => void;
}) {
  const { message, modal } = App.useApp();
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const endpoint = base ?? `/api/db/servers/${serverId}`;
  useEffect(() => {
    let active = true;
    void request<{ password: string }>(`${endpoint}/root-password/reveal`, {
      method: 'POST',
    })
      .then((result) => {
        if (active) setPassword(result.password);
      })
      .catch((e: Error) => {
        if (active) setError(e.message);
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [endpoint]);
  const submit = async (confirmation?: string) => {
    setSaving(true);
    try {
      if (local) {
        const result = await request<{ taskId: string }>(
          `${endpoint}/root-password/reset`,
          { method: 'POST', data: { password, confirmation } },
        );
        onTask?.(result.taskId);
      } else {
        await request(`${endpoint}/root-password`, {
          method: 'PUT',
          data: { password },
        });
        void message.success(
          translate('ui.the_root_password_has_been_modified'),
        );
        onSaved();
      }
      onClose();
    } finally {
      setSaving(false);
    }
  };
  const confirm = () => {
    let value = '';
    modal.confirm({
      title: translate('ui.force_the_root_password_to_reset_the_machine'),
      content: (
        <Space direction="vertical">
          <span>
            {translate('ui.mysql_will_be_restarted_briefly_without_using_the')}
          </span>
          <Input
            aria-label={translate(
              'ui.confirm_that_the_root_password_is_being_reset',
            )}
            placeholder={translate(
              'ui.type_2',
              confirmations.rootPassword.label,
            )}
            onChange={(e) => {
              value = e.target.value;
            }}
          />
        </Space>
      ),
      okText: translate('ui.confirm_reset'),
      okButtonProps: { danger: true },
      onOk: () => {
        if (value !== confirmations.rootPassword.label) {
          void message.error(
            translate('ui.enter_2', confirmations.rootPassword.label),
          );
          return Promise.reject(
            new Error(translate('ui.the_confirmation_text_does_not_match')),
          );
        }
        return submit(confirmations.rootPassword.code);
      },
    });
  };
  return (
    <Modal
      open
      title={translate('ui.root_password')}
      width={620}
      styles={{ body: { paddingBlock: 24 } }}
      onCancel={onClose}
      closable={!saving}
      cancelButtonProps={{ disabled: saving }}
      confirmLoading={saving}
      okText={
        local ? translate('ui.force_reset') : translate('ui.change_password')
      }
      okButtonProps={{ disabled: loading || !password || (!local && !!error) }}
      onOk={() => (local ? confirm() : void submit())}
    >
      {error && (
        <Alert type="warning" message={error} style={{ marginBottom: 20 }} />
      )}
      <Form
        layout="horizontal"
        labelCol={{ flex: '100px' }}
        wrapperCol={{ flex: 1 }}
        colon={false}
      >
        <Form.Item
          label={translate('ui.root_password')}
          style={{ marginBottom: 12 }}
        >
          <Space.Compact style={{ width: '100%' }}>
            <Input
              aria-label={translate('ui.root_password')}
              autoComplete="off"
              value={password}
              disabled={loading || saving}
              onChange={(e) => setPassword(e.target.value)}
            />
            <Tooltip title={translate('ui.random_password')}>
              <Button
                aria-label={translate('ui.generate_random_password')}
                disabled={loading || saving}
                icon={<ReloadOutlined />}
                onClick={() => {
                  const alphabet =
                    'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
                  setPassword(
                    'Aa9!' +
                      Array.from(
                        crypto.getRandomValues(new Uint8Array(16)),
                        (n) => alphabet[n % alphabet.length],
                      ).join(''),
                  );
                }}
              />
            </Tooltip>
          </Space.Compact>
        </Form.Item>
        <Form.Item label=" " style={{ marginBottom: 0 }}>
          <span style={{ color: 'var(--ant-color-text-secondary, #737373)' }}>
            {local
              ? translate('ui.displays_the_password_that_the_panel_saves_force')
              : translate('ui.displays_the_password_that_the_panel_saves_and')}
          </span>
        </Form.Item>
      </Form>
    </Modal>
  );
}
