import { bi, t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  Breadcrumb,
  Button,
  Input,
  Modal,
  Space,
  Typography,
} from 'antd';
import {
  ArrowUpOutlined,
  FileOutlined,
  FolderFilled,
  ReloadOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import ContentSizedTable from '../../components/ContentSizedTable';
import { files, type FileEntry } from '../../api/file';
import { useNodeStore } from '../../stores/node';
import { formatSize, formatTime } from '../../utils/format';
import { LAYOUT } from '../../styles/tokens';
import './DirectoryPicker.css';

type FilePickerProps = {
  title?: string;
  initialPath?: string;
  allowDirectories?: boolean;
  nodeId?: string;
  onClose: () => void;
} & (
  | { multiple?: false; onSelect: (path: string) => void }
  | {
      multiple: true;
      initialSelection?: string[];
      onSelect: (paths: string[]) => void;
    }
);

export default function FilePicker(props: FilePickerProps) {
  const {
    title = translate('ui.select_file'),
    initialPath = '/',
    allowDirectories = false,
    onClose,
  } = props;
  const currentNodeId = useNodeStore((state) => state.activeNodeId);
  const nodeId = props.nodeId ?? currentNodeId;
  const startDir =
    initialPath && initialPath !== '/'
      ? initialPath.replace(/\/+$/, '') || '/'
      : '/';
  const [path, setPath] = useState(startDir);
  const [address, setAddress] = useState(startDir);
  const [page, setPage] = useState(1);
  const [selection, setSelection] = useState<string[]>(
    () => (props.multiple ? props.initialSelection : undefined) ?? [],
  );
  const selected = selection[0];

  const query = useQuery({
    queryKey: ['file-picker-list', nodeId, path, page],
    queryFn: ({ signal }) =>
      files<{ path: string; list: FileEntry[]; total: number }>('/list', {
        params: {
          path,
          page,
          page_size: 20,
          sort: 'name',
          order: 'asc',
        },
        headers: { 'X-Panel-Node': nodeId },
        signal,
      }),
  });

  const current = query.data?.path || path;

  function go(next: string) {
    const cleaned = next.trim() || '/';
    setPath(cleaned);
    setAddress(cleaned);
    if (!props.multiple) setSelection([]);
    setPage(1);
  }

  const parts = current.split('/').filter(Boolean);

  return (
    <Modal
      title={title}
      open
      centered
      width={LAYOUT.trashModalWidth}
      onCancel={onClose}
      onOk={() => {
        if (props.multiple) {
          props.onSelect(selection);
          return;
        }
        const target = selected ?? (allowDirectories ? current : undefined);
        if (target) props.onSelect(target);
      }}
      okButtonProps={{
        disabled:
          (props.multiple
            ? selection.length === 0
            : !selected && !allowDirectories) ||
          query.isFetching ||
          !!query.error,
      }}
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
          type: props.multiple ? 'checkbox' : 'radio',
          preserveSelectedRowKeys: props.multiple,
          selectedRowKeys: selection,
          onChange: (keys) => setSelection(keys.map(String)),
          getCheckboxProps: (row) => ({
            disabled: row.protected || (row.isDir && !allowDirectories),
          }),
        }}
        onRow={(row) => ({
          onClick: () => {
            if (row.protected || (row.isDir && !allowDirectories)) return;
            setSelection((prev) =>
              !props.multiple
                ? [row.path]
                : prev.includes(row.path)
                  ? prev.filter((value) => value !== row.path)
                  : [...prev, row.path],
            );
          },
          onDoubleClick: () => {
            if (row.protected) return;
            if (row.isDir) {
              go(row.path);
            } else if (!props.multiple) {
              props.onSelect(row.path);
            }
          },
        })}
        pagination={{
          current: page,
          pageSize: 20,
          total: query.data?.total,
          showSizeChanger: false,
          onChange: (value) => {
            setPage(value);
            if (!props.multiple) setSelection([]);
          },
        }}
        columns={[
          {
            title: translate('ui.name'),
            dataIndex: 'name',
            render: (_, row) =>
              row.isDir ? (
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
              ) : (
                <Space>
                  <FileOutlined />
                  <Typography.Text disabled={row.protected}>
                    {row.name}
                  </Typography.Text>
                </Space>
              ),
          },
          {
            title: translate('ui.size'),
            dataIndex: 'size',
            width: 100,
            render: (size: number | null, row) =>
              row.isDir ? '—' : formatSize(size),
          },
          {
            title: translate('ui.modified'),
            dataIndex: 'modTime',
            width: 175,
            render: formatTime,
          },
        ]}
      />
      {props.multiple ? (
        <Space wrap style={{ marginTop: 12 }}>
          <Typography.Text type="secondary">
            {bi(`已选 ${selection.length} 项`, `${selection.length} selected`)}
          </Typography.Text>
          {allowDirectories && (
            <Button
              size="small"
              disabled={
                query.isFetching || !!query.error || selection.includes(current)
              }
              onClick={() => setSelection((prev) => [...prev, current])}
            >
              {bi('选择当前目录', 'Select Current Directory')}
            </Button>
          )}
        </Space>
      ) : (
        <div style={{ marginTop: 12 }}>
          <Typography.Text>
            {allowDirectories
              ? translate('ui.current_selection')
              : translate('ui.current_selected_file_2')}
          </Typography.Text>
          <Input
            value={selected ?? (allowDirectories ? current : '')}
            placeholder={
              allowDirectories
                ? translate('ui.select_a_file_or_directory_double_click_the')
                : translate('ui.please_click_on_the_list_above_to_select')
            }
            readOnly
            aria-label={translate('ui.current_selected_file')}
          />
        </div>
      )}
    </Modal>
  );
}
