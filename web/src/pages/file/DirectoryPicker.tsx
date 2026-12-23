import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  App,
  Breadcrumb,
  Button,
  Input,
  Modal,
  Space,
  Typography,
} from 'antd';
import {
  ArrowUpOutlined,
  FolderFilled,
  PlusOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import ContentSizedTable from '../../components/ContentSizedTable';
import { files, type FileEntry } from '../../api/file';
import { useNodeStore } from '../../stores/node';
import { formatTime } from '../../utils/format';
import { LAYOUT } from '../../styles/tokens';
import './DirectoryPicker.css';

export default function DirectoryPicker({
  initialPath,
  title = translate('ui.select_folder'),
  nodeId: requestedNodeId,
  showSelectedPath = true,
  onSelect,
  onClose,
}: {
  initialPath: string;
  title?: string;
  nodeId?: string;
  showSelectedPath?: boolean;
  onSelect: (path: string) => void;
  onClose: () => void;
}) {
  const { modal, message } = App.useApp();
  const currentNodeId = useNodeStore((state) => state.activeNodeId);
  const nodeId = requestedNodeId ?? currentNodeId;
  const headers = { 'X-Panel-Node': nodeId };
  const [path, setPath] = useState(initialPath),
    [address, setAddress] = useState(initialPath),
    [keyword, setKeyword] = useState(''),
    [page, setPage] = useState(1),
    [selected, setSelected] = useState<string>();
  const query = useQuery({
    queryKey: ['file-directories', nodeId, path, keyword, page],
    queryFn: ({ signal }) =>
      files<{ path: string; list: FileEntry[]; total: number }>(
        '/directories',
        { params: { path, keyword, page, page_size: 20 }, headers, signal },
      ),
  });
  const current = query.data?.path || path;
  const target = selected || current;
  function go(next: string) {
    setPath(next);
    setAddress(next);
    setSelected(undefined);
    setPage(1);
    setKeyword('');
  }
  const parts = current.split('/').filter(Boolean);
  return (
    <Modal
      title={title}
      open
      width={LAYOUT.trashModalWidth}
      onCancel={onClose}
      onOk={() => onSelect(target)}
      okButtonProps={{ disabled: query.isFetching || !!query.error }}
      okText={translate('ui.confirm_2')}
    >
      <div className="file-picker-toolbar">
        <Button
          icon={<ArrowUpOutlined />}
          aria-label={translate('ui.upper_directory')}
          disabled={current === '/'}
          onClick={() => go(current.slice(0, current.lastIndexOf('/')) || '/')}
        />
        <Input.Search
          aria-label={translate('ui.absolute_directory_path')}
          value={address}
          onChange={(event) => setAddress(event.target.value)}
          onSearch={go}
          enterButton={translate('ui.go')}
        />
        <Button
          icon={<ReloadOutlined />}
          aria-label={translate('ui.refresh_directory')}
          loading={query.isFetching}
          onClick={() => void query.refetch()}
        />
      </div>
      <Breadcrumb
        items={[
          {
            title: (
              <Button type="link" size="small" onClick={() => go('/')}>
                {translate('ui.root_directory')}
              </Button>
            ),
          },
          ...parts.map((name, index) => ({
            title: (
              <Button
                type="link"
                size="small"
                onClick={() => go('/' + parts.slice(0, index + 1).join('/'))}
              >
                {name}
              </Button>
            ),
          })),
        ]}
      />
      <div className="file-picker-toolbar">
        <Button
          icon={<PlusOutlined />}
          onClick={() => {
            let name = '';
            modal.confirm({
              title: translate('ui.new_folder'),
              content: (
                <Input
                  autoFocus
                  aria-label={translate('ui.folder_name_2')}
                  placeholder={translate('ui.please_enter_a_folder_name')}
                  onChange={(event) => {
                    name = event.target.value;
                  }}
                />
              ),
              onOk: async () => {
                name = name.trim();
                if (
                  !name ||
                  name === '.' ||
                  name === '..' ||
                  name.includes('/')
                ) {
                  void message.error(translate('ui.enter_a_valid_folder_name'));
                  return Promise.reject(
                    new Error(translate('ui.invalid_folder_name')),
                  );
                }
                const path = `${current === '/' ? '' : current}/${name}`;
                await files('/create', {
                  method: 'POST',
                  data: { path, type: 'dir' },
                  headers,
                });
                setSelected(path);
                await query.refetch();
              },
            });
          }}
        >
          {translate('ui.new_folder')}
        </Button>
        <Input.Search
          key={current}
          placeholder={translate('ui.search_folders')}
          allowClear
          onSearch={(value) => {
            setKeyword(value);
            setPage(1);
            setSelected(undefined);
          }}
        />
      </div>
      {query.error && <Alert type="error" message={query.error.message} />}
      <ContentSizedTable<FileEntry>
        legacySizing
        fillColumn="name"
        rowKey="path"
        size="small"
        loading={query.isLoading}
        dataSource={query.data?.list}
        scroll={{ y: 340 }}
        rowSelection={{
          type: 'radio',
          selectedRowKeys: selected ? [selected] : [],
          onChange: (keys) => setSelected(String(keys[0])),
          getCheckboxProps: (row) => ({ disabled: row.protected }),
        }}
        onRow={(row) => ({
          onClick: () => {
            if (!row.protected) setSelected(row.path);
          },
          onDoubleClick: () => {
            if (!row.protected) go(row.path);
          },
        })}
        pagination={{
          current: page,
          pageSize: 20,
          total: query.data?.total,
          showSizeChanger: false,
          onChange: (value) => {
            setPage(value);
            setSelected(undefined);
          },
        }}
        columns={[
          {
            title: translate('ui.name'),
            dataIndex: 'name',
            render: (_, row) => (
              <Button
                type="link"
                size="small"
                disabled={row.protected}
                onClick={(e) => {
                  e.stopPropagation();
                  go(row.path);
                }}
              >
                <Space>
                  <FolderFilled />
                  {row.name}
                </Space>
              </Button>
            ),
          },
          {
            title: translate('ui.modified'),
            dataIndex: 'modTime',
            width: 185,
            render: formatTime,
          },
          {
            title: translate('ui.permission_owner'),
            width: 160,
            render: (_, row) => `${row.mode} / ${row.owner}`,
          },
        ]}
      />
      {showSelectedPath && (
        <>
          <Typography.Text>
            {translate('ui.synchronising_folder_3')}
          </Typography.Text>
          <Input
            value={target}
            readOnly
            aria-label={translate('ui.current_selected_folder')}
          />
        </>
      )}
    </Modal>
  );
}
