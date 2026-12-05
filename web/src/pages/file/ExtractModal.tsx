import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  Button,
  Checkbox,
  Collapse,
  Form,
  Input,
  Modal,
  Select,
} from 'antd';
import { FolderOpenOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { files } from '../../api/file';
import { LAYOUT } from '../../styles/tokens';
import DirectoryPicker from './DirectoryPicker';

export default function ExtractModal({
  path,
  destination,
  onClose,
  onStarted,
}: {
  path: string;
  destination: string;
  onClose: () => void;
  onStarted: (id: string) => void;
}) {
  const [form] = Form.useForm();
  const [picking, setPicking] = useState(false),
    [busy, setBusy] = useState(false);
  const supportsPassword = /\.(zip|7z|rar)$/i.test(path);
  const accounts = useQuery({
    queryKey: ['file-identities'],
    queryFn: () => files<{ users: { name: string }[] }>('/identities'),
  });
  return (
    <>
      <Modal
        open
        title={translate('ui.unpressure_file_s', path.split('/').pop())}
        width={LAYOUT.shellWidth}
        maskClosable={false}
        onCancel={onClose}
        confirmLoading={busy}
        okText={translate('ui.unpressure')}
        onOk={async () => {
          const values = await form.validateFields();
          setBusy(true);
          try {
            const result = await files<{ taskId: string }>('/extract', {
              method: 'POST',
              data: { path, ...values },
            });
            onStarted(result.taskId);
            onClose();
          } finally {
            setBusy(false);
          }
        }}
      >
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          wrapperCol={{ flex: 1 }}
          colon={false}
          initialValues={{
            dest: destination,
            smartFolder: false,
            password: '',
            encoding: 'UTF-8',
            dirMode: '755',
            owner: 'root',
            overwrite: false,
          }}
        >
          <Form.Item label={translate('ui.file_name')}>
            <Input value={path.split('/').pop()} readOnly />
          </Form.Item>
          <Form.Item
            name="dest"
            label={translate('ui.unpressure_to')}
            rules={[{ required: true }]}
          >
            <Input
              addonAfter={
                <Button
                  type="text"
                  size="small"
                  icon={<FolderOpenOutlined />}
                  aria-label={translate('ui.select_the_depressure_directory')}
                  onClick={() => setPicking(true)}
                />
              }
            />
          </Form.Item>
          <Form.Item
            name="smartFolder"
            label=" "
            valuePropName="checked"
            extra={translate(
              'ui.directly_decompresses_when_containing_a_single_top_level',
            )}
          >
            <Checkbox>{translate('ui.smart_new_folder')}</Checkbox>
          </Form.Item>
          <Form.Item
            name="password"
            label={translate('ui.counterpression_password')}
            extra={
              !supportsPassword
                ? translate(
                    'ui.leave_the_password_blank_this_archive_format_does',
                  )
                : undefined
            }
          >
            <Input.Password
              autoComplete="new-password"
              disabled={!supportsPassword}
              placeholder={
                supportsPassword
                  ? translate('ui.leave_empty_without_password')
                  : translate(
                      'ui.this_archive_format_does_not_support_passwords',
                    )
              }
            />
          </Form.Item>
          <Form.Item name="encoding" label={translate('ui.encoding')}>
            <Select
              options={['UTF-8', 'GB18030', 'GBK'].map((value) => ({
                value,
                label: value,
              }))}
            />
          </Form.Item>
          <Form.Item name="overwrite" label=" " valuePropName="checked">
            <Checkbox>
              {translate('ui.overwrite_normal_file_with_the_same_name')}
            </Checkbox>
          </Form.Item>
          <Collapse
            ghost
            items={[
              {
                key: 'advanced',
                label: translate('ui.advanced_options'),
                children: (
                  <>
                    <Form.Item
                      name="dirMode"
                      label={translate('ui.depressor_directory_privileges')}
                      rules={[
                        {
                          required: true,
                          pattern: /^[0-7]{3}$/,
                          message: translate(
                            'ui.please_enter_3_octimal_permissions',
                          ),
                        },
                      ]}
                    >
                      <Input maxLength={3} />
                    </Form.Item>
                    <Form.Item
                      name="owner"
                      label={translate('ui.owner')}
                      rules={[{ required: true }]}
                    >
                      <Select
                        showSearch
                        loading={accounts.isFetching}
                        options={accounts.data?.users.map((user) => ({
                          value: user.name,
                          label: user.name,
                        }))}
                      />
                    </Form.Item>
                  </>
                ),
              },
            ]}
          />
          {accounts.error && (
            <Alert type="error" message={accounts.error.message} />
          )}
          <Alert
            type="info"
            message={translate('ui.default_to_keep_the_same_name_file_when')}
          />
        </Form>
      </Modal>
      {picking && (
        <DirectoryPicker
          initialPath={form.getFieldValue('dest') || destination}
          onClose={() => setPicking(false)}
          onSelect={(value) => {
            form.setFieldValue('dest', value);
            setPicking(false);
          }}
        />
      )}
    </>
  );
}
