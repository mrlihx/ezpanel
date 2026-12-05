import { t as translate } from '../../i18n';
import { useState } from 'react';
import { removeCachedRows } from '../../utils/removeCachedRows';
import {
  Alert,
  App,
  Button,
  Form,
  Input,
  Modal,
  Space,
  Tooltip,
  Typography,
  theme,
  Grid,
} from 'antd';
import { RotateCw } from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import ContentSizedTable from '../../components/ContentSizedTable';
import { request } from '../../api/client';
import { LAYOUT, MONO_FONT } from '../../styles/tokens';
import { formatSize } from '../../utils/format';

type Collection = {
  name: string;
  count: number | null;
  size: number | null;
  average: number | null;
  storage: number | null;
  indexes: number | null;
  indexSize: number | null;
  notice: string;
};
type Document = Record<string, unknown>;
const bytes = (value: number | null) =>
  value === null ? '—' : formatSize(value);
const idText = (value: unknown) =>
  typeof value === 'object' && value !== null && '$oid' in value
    ? String(value.$oid)
    : typeof value === 'string'
      ? value
      : JSON.stringify(value);
export default function MongoDataModal({
  prefix,
  database,
  readOnly,
  onClose,
  onChanged,
}: {
  prefix: string;
  database: string;
  readOnly: boolean;
  onClose: () => void;
  onChanged: () => void;
}) {
  const fixedActions = Grid.useBreakpoint().lg ? 'right' : undefined;
  const { modal } = App.useApp();
  const { token } = theme.useToken();
  const client = useQueryClient();
  const [page, setPage] = useState(1),
    [size, setSize] = useState(10);
  const [collection, setCollection] = useState(''),
    [docPage, setDocPage] = useState(1),
    [docSize, setDocSize] = useState(10);
  const [editor, setEditor] = useState<{
      kind: 'collection' | 'document';
      document?: Document;
    }>(),
    [busy, setBusy] = useState(false);
  const [form] = Form.useForm();
  const collections = useQuery({
    queryKey: ['mongo-collections', prefix, database, page, size],
    queryFn: () =>
      request<{ list: Collection[]; total: number }>(`${prefix}/collections`, {
        params: { database, page, page_size: size },
      }),
  });
  const documents = useQuery({
    queryKey: [
      'mongo-documents',
      prefix,
      database,
      collection,
      docPage,
      docSize,
    ],
    queryFn: () =>
      request<{ list: Document[]; total: number; truncated: boolean }>(
        `${prefix}/documents`,
        { params: { database, collection, page: docPage, page_size: docSize } },
      ),
    enabled: !!collection,
  });
  const locked = readOnly || collection.startsWith('system.');
  function refresh() {
    void client.invalidateQueries({
      queryKey: ['mongo-collections', prefix, database],
    });
    void client.invalidateQueries({
      queryKey: ['mongo-documents', prefix, database],
    });
    onChanged();
  }
  function open(kind: 'collection' | 'document', document?: Document) {
    form.resetFields();
    form.setFieldsValue({
      document: document
        ? JSON.stringify(document, null, 2)
        : kind === 'collection'
          ? ''
          : '{}',
    });
    setEditor({ kind, document });
  }
  return (
    <>
      <Modal
        zIndex={token.zIndexPopupBase}
        title={translate('ui.fall_together', database)}
        open
        onCancel={onClose}
        footer={null}
        width={LAYOUT.toolboxWidth}
      >
        <Space style={{ marginBottom: 16 }}>
          <Button
            type="primary"
            disabled={readOnly}
            onClick={() => open('collection')}
          >
            {translate('ui.add_a_set')}
          </Button>
          <Button
            icon={<RotateCw size={16} strokeWidth={1.9} />}
            aria-label={translate('ui.refresh_collective')}
            loading={collections.isFetching}
            onClick={() => void collections.refetch()}
          />
        </Space>
        {collections.error && (
          <Alert type="error" message={collections.error.message} />
        )}
        <ContentSizedTable<Collection>
          fillColumn="name"
          rowKey="name"
          size="middle"
          loading={collections.isLoading}
          dataSource={collections.data?.list}
          pagination={{
            current: page,
            pageSize: size,
            total: collections.data?.total,
            showSizeChanger: true,
            pageSizeOptions: [10, 20, 50, 100],
            showTotal: (total) => translate('ui.entries', total),
            onChange: (p, s) => {
              setPage(p);
              setSize(s);
            },
          }}
          columns={[
            {
              title: translate('ui.pool_name'),
              dataIndex: 'name',
              width: 150,
              ellipsis: true,
            },
            {
              title: translate('ui.number_of_documents'),
              dataIndex: 'count',
              width: 100,
              render: (value) => value ?? '—',
            },
            {
              title: (
                <Tooltip
                  title={translate(
                    'ui.logical_size_of_document_not_compressed_does_not',
                  )}
                >
                  {translate('ui.size_in_memory')}
                </Tooltip>
              ),
              dataIndex: 'size',
              width: 130,
              render: bytes,
            },
            {
              title: translate('ui.average_size_of_object'),
              dataIndex: 'average',
              width: 130,
              render: bytes,
            },
            {
              title: translate('ui.storage_size'),
              dataIndex: 'storage',
              width: 115,
              render: bytes,
            },
            {
              title: translate('ui.number_of_indexes'),
              dataIndex: 'indexes',
              width: 100,
              render: (value) => value ?? '—',
            },
            {
              title: translate('ui.index_size'),
              dataIndex: 'indexSize',
              width: 115,
              render: bytes,
            },
            {
              title: translate('ui.actions_2'),
              fixed: fixedActions,
              width: 170,
              render: (_, row) => (
                <Space size={4}>
                  <Tooltip title={row.notice || undefined}>
                    <Button
                      type="link"
                      size="small"
                      onClick={() => {
                        setCollection(row.name);
                        setDocPage(1);
                      }}
                    >
                      {translate('ui.detailed_data')}
                    </Button>
                  </Tooltip>
                  <Button
                    type="link"
                    size="small"
                    danger
                    disabled={readOnly || row.name.startsWith('system.')}
                    onClick={() =>
                      modal.confirm({
                        zIndex: token.zIndexPopupBase + 30,
                        title: translate('ui.remove_pool', row.name),
                        content: translate(
                          'ui.all_documents_and_indexes_in_the_collection_will',
                        ),
                        okButtonProps: { danger: true },
                        onOk: async () => {
                          await request(`${prefix}/collections`, {
                            method: 'DELETE',
                            params: { database, collection: row.name },
                            data: { confirmName: row.name },
                          });
                          await removeCachedRows<Collection>(
                            client,
                            ['mongo-collections', prefix, database],
                            (item) => item.name === row.name,
                          );
                          client.removeQueries({
                            queryKey: [
                              'mongo-documents',
                              prefix,
                              database,
                              row.name,
                            ],
                          });
                        },
                      })
                    }
                  >
                    {translate('ui.delete_3')}
                  </Button>
                </Space>
              ),
            },
          ]}
        />
        {collections.data?.list.some((row) => row.notice) && (
          <Alert
            type="warning"
            message={translate(
              'ui.partial_aggregation_statistics_are_not_available_and_may',
            )}
          />
        )}
      </Modal>
      <Modal
        zIndex={token.zIndexPopupBase + 10}
        title={translate('ui.gather_scoffs_details', collection)}
        open={!!collection}
        onCancel={() => setCollection('')}
        footer={null}
        width={LAYOUT.toolboxWidth}
      >
        <div
          style={{
            display: 'flex',
            justifyContent: 'space-between',
            marginBottom: 16,
          }}
        >
          <Button
            type="primary"
            disabled={locked}
            onClick={() => open('document')}
          >
            {translate('ui.add_document')}
          </Button>
          <Button
            icon={<RotateCw size={16} strokeWidth={1.9} />}
            aria-label={translate('ui.refresh_document')}
            loading={documents.isFetching}
            onClick={() => void documents.refetch()}
          />
        </div>
        {documents.error && (
          <Alert type="error" message={documents.error.message} />
        )}
        {documents.data?.truncated && (
          <Alert
            type="warning"
            message={translate('ui.this_page_reached_the_2_mib_read_limit')}
          />
        )}
        <ContentSizedTable<Document>
          fillColumn={translate('ui.document_contents_2')}
          rowKey={(row) => JSON.stringify(row._id)}
          size="middle"
          dataSource={documents.data?.list}
          loading={documents.isLoading}
          pagination={{
            current: docPage,
            pageSize: docSize,
            total: documents.data?.total,
            showSizeChanger: true,
            pageSizeOptions: [1, 10, 20, 50, 100],
            showTotal: (total) => translate('ui.entries', total),
            onChange: (p, s) => {
              setDocPage(p);
              setDocSize(s);
            },
          }}
          columns={[
            {
              title: translate('ui.pool_name'),
              width: 140,
              render: () => collection,
            },
            {
              title: translate('ui.document_id'),
              width: 260,
              ellipsis: true,
              render: (_, row) => (
                <Typography.Text copyable>{idText(row._id)}</Typography.Text>
              ),
            },
            {
              title: translate('ui.document_contents_2'),
              ellipsis: true,
              render: (_, row) => {
                const content = JSON.stringify(row);
                return (
                  <Tooltip
                    title={
                      content.length > 2048
                        ? content.slice(0, 2048) + '…'
                        : content
                    }
                  >
                    <span style={{ fontFamily: MONO_FONT }}>
                      {content.length > 300
                        ? content.slice(0, 300) + '…'
                        : content}
                    </span>
                  </Tooltip>
                );
              },
            },
            {
              title: translate('ui.actions_2'),
              fixed: fixedActions,
              width: 120,
              render: (_, row) => (
                <Space size={4}>
                  <Button
                    type="link"
                    size="small"
                    disabled={locked}
                    onClick={() => open('document', row)}
                  >
                    {translate('ui.edit_3')}
                  </Button>
                  <Button
                    type="link"
                    size="small"
                    danger
                    disabled={locked}
                    onClick={() =>
                      modal.confirm({
                        zIndex: token.zIndexPopupBase + 30,
                        title: translate('ui.delete_this_document'),
                        content: translate('ui.document_id_2', idText(row._id)),
                        okButtonProps: { danger: true },
                        onOk: async () => {
                          await request(`${prefix}/documents`, {
                            method: 'DELETE',
                            params: { database, collection },
                            data: { id: row._id },
                          });
                          await removeCachedRows<Document>(
                            client,
                            ['mongo-documents', prefix, database, collection],
                            (item) =>
                              JSON.stringify(item._id) ===
                              JSON.stringify(row._id),
                          );
                          void client.invalidateQueries({
                            queryKey: ['mongo-collections', prefix, database],
                            refetchType: 'none',
                          });
                        },
                      })
                    }
                  >
                    {translate('ui.delete_3')}
                  </Button>
                </Space>
              ),
            },
          ]}
        />
      </Modal>
      <Modal
        zIndex={token.zIndexPopupBase + 20}
        maskClosable={false}
        title={
          editor?.kind === 'collection'
            ? translate('ui.add_a_set')
            : editor?.document
              ? translate('ui.edit_document')
              : translate('ui.add_document')
        }
        open={!!editor}
        width={LAYOUT.databaseModalWidth}
        onCancel={() => setEditor(undefined)}
        confirmLoading={busy}
        onOk={async () => {
          const values = await form.validateFields();
          setBusy(true);
          try {
            if (editor?.kind === 'collection') {
              await request(`${prefix}/collections`, {
                method: 'POST',
                params: { database },
                data: {
                  name: values.name,
                  ...(values.document?.trim()
                    ? { document: JSON.parse(values.document) }
                    : {}),
                },
              });
            } else {
              await request(`${prefix}/documents`, {
                method: editor?.document ? 'PUT' : 'POST',
                params: { database, collection },
                data: {
                  ...(editor?.document ? { id: editor.document._id } : {}),
                  document: JSON.parse(values.document),
                },
              });
            }
            setEditor(undefined);
            refresh();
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
        >
          {editor?.kind === 'collection' && (
            <Form.Item
              name="name"
              label={translate('ui.pool_name')}
              rules={[
                {
                  required: true,
                  pattern: /^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,119}$/,
                },
              ]}
            >
              <Input />
            </Form.Item>
          )}
          <Form.Item
            name="document"
            label={translate('ui.document_contents_2')}
            extra={
              editor?.kind === 'collection'
                ? translate('ui.select_to_fill_the_first_document_will_be')
                : editor?.document
                  ? translate('ui.id_cannot_be_modified_using_extended_json_to')
                  : undefined
            }
            rules={[
              { required: editor?.kind !== 'collection' },
              {
                validator: (_, value) => {
                  if (!value?.trim() && editor?.kind === 'collection')
                    return Promise.resolve();
                  try {
                    const parsed = JSON.parse(value);
                    return parsed &&
                      typeof parsed === 'object' &&
                      !Array.isArray(parsed)
                      ? Promise.resolve()
                      : Promise.reject(
                          new Error(translate('ui.enter_a_json_object')),
                        );
                  } catch {
                    return Promise.reject(
                      new Error(translate('ui.invalid_json_format')),
                    );
                  }
                },
              },
            ]}
          >
            <Input.TextArea rows={14} style={{ fontFamily: MONO_FONT }} />
          </Form.Item>
        </Form>
      </Modal>
    </>
  );
}
