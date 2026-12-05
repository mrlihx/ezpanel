import { t as translate } from '../../i18n';
import { Descriptions, Input, Typography } from 'antd';
import { FileText, Folder } from 'lucide-react';
import ContentSizedTable from '../../components/ContentSizedTable';
import type { FileEntry, FileProperties } from '../../api/file';
import { formatSize, formatTime } from '../../utils/format';
import { DirectorySize } from './MetadataCells';

export default function PropertyInfo({
  data,
  entry,
  details = false,
}: {
  data?: FileProperties;
  entry: FileEntry;
  details?: boolean;
}) {
  const file = data?.entry || entry;
  const size = file.isDir ? (
    <DirectorySize entry={file} />
  ) : file.size === null ? (
    '—'
  ) : (
    formatSize(file.size)
  );
  const values = [
    { key: 'name', label: translate('ui.file_name'), children: file.name },
    {
      key: 'type',
      label: translate('ui.type'),
      children:
        data?.type ||
        (file.isDir ? translate('ui.folders') : translate('ui.files')),
    },
    {
      key: 'path',
      label: translate('ui.file_path'),
      children: (
        <Typography.Text copyable className="file-property-value">
          {file.path}
        </Typography.Text>
      ),
    },
    { key: 'size', label: translate('ui.size'), children: size },
    {
      key: 'access',
      label: translate('ui.visits_2'),
      children: data?.accessTime ? formatTime(data.accessTime) : '—',
    },
    {
      key: 'modified',
      label: translate('ui.modified'),
      children: formatTime(file.modTime),
    },
    {
      key: 'change',
      label: translate('ui.metadata_change_time'),
      children: data?.changeTime ? formatTime(data.changeTime) : '—',
    },
    {
      key: 'md5',
      label: translate('ui.document_md5'),
      children: data?.md5 || '—',
    },
    {
      key: 'sha1',
      label: translate('ui.document_sha1'),
      children: data?.sha1 || '—',
    },
    {
      key: 'owner',
      label: translate('ui.users_to_whom'),
      children: file.owner,
    },
    {
      key: 'group',
      label: translate('ui.group_of_which'),
      children: file.group,
    },
    {
      key: 'mode',
      label: translate('ui.file_permissions'),
      children: file.mode,
    },
    {
      key: 'attributes',
      label: translate('ui.special_permissions'),
      children: data?.attributes || '—',
    },
    { key: 'uid', label: translate('ui.userid'), children: data?.uid ?? '—' },
    {
      key: 'gid',
      label: translate('ui.user_groupid'),
      children: data?.gid ?? '—',
    },
    {
      key: 'links',
      label: translate('ui.number_of_inode_links'),
      children: data?.links ?? '—',
    },
    {
      key: 'inode',
      label: translate('ui.inode_node'),
      children: data?.inode ?? '—',
    },
    {
      key: 'inode-mode',
      label: translate('ui.inode_protection_mode'),
      children: data?.inodeMode ?? '—',
    },
    {
      key: 'device',
      label: translate('ui.inode_presence_equipment'),
      children: data?.device ?? '—',
    },
    ...(data?.linkTarget
      ? [
          {
            key: 'link',
            label: translate('ui.linked_targets'),
            children: data.linkTarget,
          },
        ]
      : []),
  ];
  if (details)
    return (
      <ContentSizedTable
        legacySizing
        fillColumn="value"
        rowKey="key"
        size="small"
        pagination={false}
        scroll={{ y: 520 }}
        dataSource={values.map(({ children, ...row }) => ({
          ...row,
          value: children,
        }))}
        columns={[
          { title: translate('ui.properties'), dataIndex: 'label', width: 180 },
          {
            title: translate('ui.value_2'),
            dataIndex: 'value',
            render: (value) => (
              <span className="file-property-value">{value}</span>
            ),
          },
        ]}
      />
    );
  const group = (keys: string[]) =>
    values.filter((value) => keys.includes(value.key));
  return (
    <>
      <div className="file-property-heading">
        {file.isDir ? (
          <Folder
            size={42}
            strokeWidth={1.5}
            fill="currentColor"
            style={{ color: 'var(--ant-color-primary)', flexShrink: 0 }}
          />
        ) : (
          <FileText
            size={42}
            strokeWidth={1.5}
            style={{ color: 'var(--ant-color-text-secondary)', flexShrink: 0 }}
          />
        )}
        <Input
          value={file.name}
          readOnly
          aria-label={translate('ui.file_name_2')}
        />
      </div>
      {[
        group(['type', 'path', 'size', 'link']),
        group(['mode', 'group', 'owner']),
        group(['access', 'modified']),
      ].map((items, index) => (
        <div className="file-property-group" key={index}>
          <Descriptions column={1} items={items} labelStyle={{ width: 150 }} />
        </div>
      ))}
    </>
  );
}
