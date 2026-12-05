import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Space,
  Switch,
  Table,
  Typography,
} from 'antd';
import { FolderOpen, Plus } from 'lucide-react';
import { files } from '../../api/file';
import { t } from '../../i18n';
import { useAuth } from '../../stores/auth';
import { removeCachedRows } from '../../utils/removeCachedRows';
import DirectoryPicker from './DirectoryPicker';

type WebDAVValues = {
  directory: string;
  remark?: string;
  domain: string;
  auth: boolean;
  username?: string;
  password?: string;
  uploadMiB: number;
  sslEnabled?: boolean;
};

type WebDAVShare = {
  id: string;
  directory: string;
  remark?: string;
  url: string;
  origin: string;
  auth: boolean;
  username: string;
  uploadMiB: number;
};

export default function WebDAVModal({
  directory,
  onClose,
}: {
  directory: string;
  onClose: () => void;
}) {
  const client = useQueryClient();
  const userID = useAuth((state) => state.user?.id);
  const isAdmin = useAuth((state) => state.user?.role === 'admin');
  const listKey = ['file-webdav', userID] as const;
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(10);
  const [dialog, setDialog] = useState<{ id?: string; values: WebDAVValues }>();
  const closeDialog = () => {
    form.resetFields();
    setDialog(undefined);
  };
  const [picker, setPicker] = useState<string>();
  const [form] = Form.useForm<WebDAVValues>();
  const requiresAuth = Form.useWatch('auth', form);
  const list = useQuery({
    queryKey: [...listKey, page, size],
    queryFn: ({ signal }) =>
      files<{ list: WebDAVShare[]; total: number }>('/webdav', {
        params: { page, page_size: size },
        signal,
      }),
  });
  const save = useMutation({
    mutationFn: ({ id, data }: { id?: string; data: WebDAVValues }) =>
      files<WebDAVShare>(id ? `/webdav/${id}` : '/webdav', {
        method: id ? 'PUT' : 'POST',
        data,
      }),
    onSuccess: (_, { id }) => {
      closeDialog();
      if (!id) setPage(1);
      void client.invalidateQueries({ queryKey: listKey });
    },
  });
  const edit = useMutation({
    mutationFn: (id: string) =>
      files<{ share: WebDAVShare; password: string }>(`/webdav/${id}`),
    onSuccess: ({ share, password }) => {
      setDialog({
        id: share.id,
        values: {
          directory: share.directory,
          remark: share.remark,
          domain: share.origin,
          auth: share.auth,
          username: share.username,
          password,
          uploadMiB: share.uploadMiB,
          sslEnabled: share.origin.startsWith('https://'),
        },
      });
      edit.reset();
    },
  });
  return (
    <>
      <Modal open title="WebDAV" width={980} footer={null} onCancel={onClose}>
        <Space style={{ marginBlockEnd: 16 }}>
          <Button
            type="primary"
            icon={<Plus size={16} />}
            disabled={!list.data || edit.isPending}
            onClick={() =>
              setDialog({
                values: {
                  directory,
                  domain: '',
                  auth: isAdmin,
                  uploadMiB: 100,
                },
              })
            }
          >
            {t('ui.webdav_create')}
          </Button>
        </Space>
        {list.error && (
          <Alert type="error" showIcon message={list.error.message} />
        )}
        <Table<WebDAVShare>
          rowKey="id"
          loading={list.isPending}
          dataSource={list.data?.list}
          scroll={{ x: 1050 }}
          pagination={{
            current: page,
            pageSize: size,
            total: list.data?.total,
            showSizeChanger: true,
            onChange: (next, pageSize) => {
              setPage(next);
              setSize(pageSize);
            },
          }}
          columns={[
            {
              title: t('ui.webdav_directory'),
              dataIndex: 'directory',
              ellipsis: true,
              width: 190,
            },
            {
              title: t('ui.webdav_url'),
              dataIndex: 'url',
              width: 320,
              render: (url: string) => (
                <Typography.Text copyable>{url}</Typography.Text>
              ),
            },
            {
              title: t('ui.webdav_auth'),
              width: 145,
              render: (_, row) =>
                row.auth ? row.username : t('ui.webdav_anonymous_readonly'),
            },
            {
              title: t('ui.webdav_upload_limit'),
              width: 145,
              render: (_, row) => (row.auth ? `${row.uploadMiB} MiB` : '—'),
            },
            {
              title: t('ui.notes'),
              dataIndex: 'remark',
              ellipsis: true,
              width: 160,
              render: (remark?: string) => remark || '—',
            },
            {
              title: t('ui.actions'),
              key: 'actions',
              fixed: 'right',
              width: 150,
              render: (_, row) => (
                <Space size={0}>
                  <Button
                    type="link"
                    loading={edit.isPending && edit.variables === row.id}
                    disabled={(row.auth && !isAdmin) || edit.isPending}
                    onClick={() => edit.mutate(row.id)}
                  >
                    {t('ui.edit')}
                  </Button>
                  <Popconfirm
                    title={t('ui.webdav_delete_confirm')}
                    onConfirm={async () => {
                      await files(`/webdav/${row.id}`, { method: 'DELETE' });
                      await removeCachedRows<WebDAVShare>(
                        client,
                        listKey,
                        (item) => item.id === row.id,
                      );
                    }}
                  >
                    <Button type="link" danger>
                      {t('ui.delete_2')}
                    </Button>
                  </Popconfirm>
                </Space>
              ),
            },
          ]}
        />
      </Modal>
      <Modal
        open={!!dialog}
        title={t(dialog?.id ? 'ui.webdav_edit' : 'ui.webdav_create')}
        width={680}
        destroyOnClose
        confirmLoading={save.isPending}
        onCancel={() => {
          if (!save.isPending) closeDialog();
        }}
        onOk={() => form.submit()}
      >
        <Form
          form={form}
          className="webdav-share-form"
          preserve={false}
          layout="horizontal"
          labelWrap
          colon={false}
          initialValues={dialog?.values}
          onFinish={(data) =>
            save.mutate({
              id: dialog?.id,
              data: {
                ...data,
                sslEnabled:
                  dialog?.id &&
                  isAdmin &&
                  data.sslEnabled !== dialog.values.sslEnabled
                    ? data.sslEnabled
                    : undefined,
              },
            })
          }
        >
          <Form.Item label={t('ui.webdav_directory')} required>
            <Space.Compact style={{ width: '100%' }}>
              <Form.Item name="directory" noStyle rules={[{ required: true }]}>
                <Input aria-label={t('ui.webdav_directory')} />
              </Form.Item>
              <Button
                icon={<FolderOpen size={16} />}
                aria-label={t('ui.select_folder')}
                onClick={() =>
                  setPicker(form.getFieldValue('directory') || directory)
                }
              />
            </Space.Compact>
          </Form.Item>
          <Form.Item
            name="domain"
            label={t('ui.webdav_domain')}
            rules={[{ required: true }]}
            extra={
              !dialog?.id && requiresAuth
                ? t('ui.webdav_https_default')
                : undefined
            }
          >
            <Input
              placeholder={
                requiresAuth
                  ? 'https://dav.example.com:8443'
                  : 'dav.example.com:8080'
              }
              readOnly={!!dialog?.id}
            />
          </Form.Item>
          <Form.Item
            name="auth"
            label={t('ui.webdav_auth')}
            valuePropName="checked"
            extra={t('ui.webdav_auth_help')}
          >
            <Switch disabled={!isAdmin || !!dialog?.id} />
          </Form.Item>
          {requiresAuth && (
            <>
              <Form.Item
                name="username"
                label={t('ui.username')}
                rules={[{ required: true }]}
              >
                <Input maxLength={128} autoComplete="off" />
              </Form.Item>
              <Form.Item label={t('ui.password')} required={!dialog?.id}>
                <Space.Compact block>
                  <Form.Item
                    name="password"
                    noStyle
                    rules={[{ required: !dialog?.id, min: 8 }]}
                  >
                    <Input.Password
                      aria-label={t('ui.password')}
                      maxLength={72}
                      autoComplete="new-password"
                      placeholder={
                        dialog?.id && !dialog.values.password
                          ? t('ui.webdav_keep_password')
                          : undefined
                      }
                    />
                  </Form.Item>
                  <Button
                    aria-label={t('ui.random_generate_password')}
                    onClick={() => {
                      const bytes = crypto.getRandomValues(new Uint8Array(12));
                      const password = Array.from(bytes, (value) =>
                        value.toString(16).padStart(2, '0'),
                      ).join('');
                      form.setFieldValue('password', password);
                    }}
                  >
                    {t('ui.random')}
                  </Button>
                </Space.Compact>
              </Form.Item>
            </>
          )}
          <Form.Item
            name="uploadMiB"
            label={t('ui.webdav_upload_limit')}
            rules={[{ required: true }]}
          >
            <InputNumber
              min={1}
              max={10240}
              precision={0}
              addonAfter="MiB"
              style={{ width: '100%' }}
            />
          </Form.Item>
          {dialog?.id && isAdmin && (
            <Form.Item
              name="sslEnabled"
              label={t('ui.webdav_ssl_settings')}
              valuePropName="checked"
              extra={t('ui.webdav_ssl_help')}
            >
              <Switch aria-label="HTTPS" />
            </Form.Item>
          )}
          <Form.Item name="remark" label={t('ui.notes')}>
            <Input maxLength={255} />
          </Form.Item>
        </Form>
      </Modal>
      {picker !== undefined && (
        <DirectoryPicker
          initialPath={picker}
          onSelect={(value) => {
            form.setFieldValue('directory', value);
            setPicker(undefined);
          }}
          onClose={() => setPicker(undefined)}
        />
      )}
    </>
  );
}
