import { bi, t as translate } from '../../i18n';
import { LOCAL_NODE_ID, useNodeStore } from '../../stores/node';
import { useState } from 'react';
import {
  Button,
  Dropdown,
  Empty,
  Space,
  Table,
  Tag,
  Tooltip,
  Typography,
  theme,
  type MenuProps,
  Grid,
} from 'antd';
import { Share2, Star } from 'lucide-react';
import { canPreviewFile, isSQLiteFile, type FileEntry } from '../../api/file';
import { formatSize, formatTime } from '../../utils/format';
import { LAYOUT } from '../../styles/tokens';
import FileIcon from './FileIcon';
import { normalizeFavoritePath } from './FavoriteDirsModal';
import { DirectorySize, FileRemark } from './MetadataCells';

export type FileAction =
  | 'open'
  | 'open-tab'
  | 'download'
  | 'copy'
  | 'move'
  | 'rename'
  | 'permissions'
  | 'properties'
  | 'compress'
  | 'extract'
  | 'delete'
  | 'locate'
  | 'share'
  | 'manage-share'
  | 'sendToNode'
  | 'diff'
  | 'favorite';
export const isArchive = (entry: FileEntry) =>
  !(entry.isDir || entry.linkIsDir) &&
  /\.(zip|tar\.gz|tgz|tar\.bz2|tbz2|tar\.xz|txz|tar\.zst|tzst|tar|7z|rar|gz|bz2|xz|zst)$/i.test(
    entry.name,
  );

export type FilePluginAction = { id: string; title: string; multiple: boolean };

type Props = {
  entries: FileEntry[];
  loading: boolean;
  search: boolean;
  directoryReadOnly: boolean;
  total: number;
  page: number;
  pageSize: number;
  sort: string;
  order: string;
  selection: React.Key[];
  mobileSelect: boolean;
  cutPaths: string[];
  favoritePaths?: Set<string>;
  onSelect: (keys: React.Key[]) => void;
  onPage: (page: number, size: number) => void;
  onSort: (field: string, order: string) => void;
  onAction: (action: FileAction, entries: FileEntry[]) => void;
  pluginActions: FilePluginAction[];
  onPlugin: (id: string, entries: FileEntry[]) => void;
  onPaste: () => void;
  onUpload: () => void;
  onTerminal?: () => void;
  canPaste: boolean;
  onCreate: (type: 'file' | 'dir') => void;
  onRefresh: () => void;
  onRemarkSaved: () => void;
};

export default function FileList(props: Props) {
  const { token } = theme.useToken();
  const desktop = Grid.useBreakpoint().lg;
  const selecting = desktop === false && props.mobileSelect;
  const { entries, selection, onSelect, onAction, favoritePaths } = props;
  const hasRemoteNodes = useNodeStore((s) =>
    s.nodes.some((n) => !n.isLocal && n.id !== LOCAL_NODE_ID),
  );
  const [contextRow, setContextRow] = useState<FileEntry | null>(null);
  const [morePath, setMorePath] = useState<string | null>(null);
  function menu(rows: FileEntry[]): MenuProps {
    const single = rows.length === 1;
    const entry = rows[0];
    const items: MenuProps['items'] = single
      ? [
          {
            key: 'open',
            label:
              entry.isDir || entry.linkIsDir || isArchive(entry)
                ? translate('ui.open_3')
                : isSQLiteFile(entry)
                  ? translate('ui.browse_sqlite_db')
                  : canPreviewFile(entry)
                    ? translate('ui.preview')
                    : translate(entry.readOnly ? 'ui.open_3' : 'ui.edit_3'),
          },
          ...(props.search
            ? [
                {
                  key: 'locate',
                  label: translate(
                    'ui.opens_the_directory_in_which_it_is_located',
                  ),
                },
              ]
            : []),
          { type: 'divider' },
          { key: 'download', label: translate('ui.download_3') },
          { key: 'share', label: translate('ui.share_file') },
          ...(hasRemoteNodes
            ? [{ key: 'sendToNode', label: bi('发送到节点', 'Send to Nodes') }]
            : []),
          ...(entry.isDir
            ? [
                {
                  key: 'favorite',
                  label: favoritePaths?.has(normalizeFavoritePath(entry.path))
                    ? translate('ui.cancel_collection')
                    : translate('ui.collection_directory_2'),
                },
              ]
            : []),
          { key: 'copy', label: translate('ui.copy_2') },
          { key: 'move', label: translate('ui.cut') },
          { key: 'rename', label: translate('ui.rename') },
          { key: 'delete', label: translate('ui.delete_3'), danger: true },
          { type: 'divider' },
          { key: 'compress', label: translate('ui.create_compression') },
          ...(isArchive(entry)
            ? [{ key: 'extract', label: translate('ui.unpressure') }]
            : []),
          { type: 'divider' },
          { key: 'properties', label: translate('ui.properties') },
        ]
      : [
          ...(rows.length === 2 &&
          rows.every((row) => !row.isDir && !row.linkIsDir)
            ? [
                { key: 'diff', label: translate('ui.file_comparison') },
                { type: 'divider' as const },
              ]
            : []),
          { key: 'copy', label: translate('ui.copy_2') },
          { key: 'move', label: translate('ui.cut') },
          ...(hasRemoteNodes
            ? [{ key: 'sendToNode', label: bi('发送到节点', 'Send to Nodes') }]
            : []),
          { key: 'delete', label: translate('ui.delete_3'), danger: true },
          { type: 'divider' },
          { key: 'compress', label: translate('ui.create_compression') },
          { key: 'permissions', label: translate('ui.permissions_2') },
        ];
    const installManaged = rows.some((row) => row.installManaged);
    const readOnly = rows.some((row) => row.readOnly);
    const pluginActions = installManaged
      ? []
      : props.pluginActions.filter((action) => single || action.multiple);
    if (pluginActions.length) {
      items.push(
        { type: 'divider' },
        ...pluginActions.map((action) => ({
          key: `plugin:${action.id}`,
          label: action.title,
        })),
      );
    }
    return {
      items: items.filter((item) => {
        if (!item || !('key' in item)) return !readOnly && !installManaged;
        const key = String(item.key);
        if (
          readOnly &&
          !['open', 'locate', 'download', 'favorite', 'properties'].includes(
            key,
          )
        )
          return false;
        if (installManaged && ['share', 'sendToNode'].includes(key))
          return false;
        return !(
          installManaged &&
          key === 'download' &&
          (entry.isDir || entry.linkIsDir)
        );
      }),
      onClick: ({ key }) => {
        if (key.startsWith('plugin:')) props.onPlugin(key.slice(7), rows);
        else onAction(key as FileAction, rows);
      },
    };
  }
  const contextEntries = contextRow
    ? selection.includes(contextRow.path)
      ? [
          contextRow,
          ...entries.filter(
            (entry) =>
              entry.path !== contextRow.path && selection.includes(entry.path),
          ),
        ]
      : [contextRow]
    : [];
  const contextMenu: MenuProps = contextRow
    ? contextRow.protected
      ? {
          items: [
            {
              key: 'protected',
              label: translate('ui.panel_directory_protected'),
              disabled: true,
            },
          ],
        }
      : menu(contextEntries)
    : {
        items: [
          { key: 'refresh', label: translate('ui.refresh_2') },
          { type: 'divider' },
          {
            key: 'file',
            label: translate('ui.new_file'),
            disabled: props.directoryReadOnly,
          },
          {
            key: 'dir',
            label: translate('ui.new_folder'),
            disabled: props.directoryReadOnly,
          },
          {
            key: 'upload',
            label: translate('ui.upload_2'),
            disabled: props.directoryReadOnly,
          },
          ...(props.onTerminal
            ? [{ key: 'terminal', label: translate('ui.terminal') }]
            : []),
          ...(props.canPaste
            ? [
                { type: 'divider' as const },
                { key: 'paste', label: translate('ui.paste') },
              ]
            : []),
        ],
        onClick: ({ key }) => {
          if (key === 'paste') props.onPaste();
          else if (key === 'upload') props.onUpload();
          else if (key === 'terminal') props.onTerminal?.();
          else if (key === 'refresh') props.onRefresh();
          else props.onCreate(key as 'file' | 'dir');
        },
      };
  return (
    <Dropdown
      menu={contextMenu}
      trigger={['contextMenu']}
      onOpenChange={(open) => {
        if (!open) setContextRow(null);
      }}
    >
      <div
        className="file-list"
        onContextMenu={(event) => {
          const rowPath = (event.target as HTMLElement)
            .closest('tr[data-row-key]')
            ?.getAttribute('data-row-key');
          const row = entries.find((entry) => entry.path === rowPath) ?? null;
          setContextRow(row);
          if (
            row &&
            !row.protected &&
            !row.readOnly &&
            !selection.includes(row.path)
          )
            onSelect([row.path]);
        }}
      >
        <Table<FileEntry>
          size="small"
          rowKey="path"
          loading={props.loading}
          dataSource={entries}
          locale={{
            emptyText: (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description={
                  props.search
                    ? translate('ui.no_matching_files_found')
                    : translate(
                        'ui.this_directory_is_empty_to_upload_or_create',
                      )
                }
              />
            ),
          }}
          scroll={{
            x: true,
            y: LAYOUT.fileTableHeight,
          }}
          rowClassName={(row) =>
            [
              props.cutPaths.includes(row.path) ? 'file-row-cut' : '',
              morePath === row.path ? 'file-row-menu-open' : '',
            ].join(' ')
          }
          rowSelection={{
            selectedRowKeys: selection,
            onChange: onSelect,
            getCheckboxProps: (row) => ({
              disabled: row.protected || row.readOnly,
            }),
          }}
          onRow={(row) => ({
            onClick: (event) => {
              if (
                row.protected ||
                row.readOnly ||
                (event.target as HTMLElement).closest(
                  'button:not(.file-name),a,input,label',
                )
              )
                return;
              onSelect(
                selecting || event.ctrlKey || event.metaKey
                  ? selection.includes(row.path)
                    ? selection.filter((key) => key !== row.path)
                    : [...selection, row.path]
                  : [row.path],
              );
            },
            onDoubleClick: (event) => {
              if (
                !selecting &&
                !row.protected &&
                !(event.target as HTMLElement).closest('button,a,input,label')
              )
                onAction('open', [row]);
            },
          })}
          pagination={
            props.search
              ? false
              : {
                  current: props.page,
                  pageSize: props.pageSize,
                  total: props.total,
                  pageSizeOptions: [100, 200, 500],
                  showSizeChanger: true,
                  showTotal: (total, range) =>
                    translate('ui.of', range[0], range[1], total),
                  onChange: props.onPage,
                }
          }
          sortDirections={['ascend', 'descend', 'ascend']}
          onChange={(_pagination, _filters, sorter, extra) => {
            if (extra.action === 'sort' && !Array.isArray(sorter)) {
              const field = sorter.field ?? sorter.columnKey;
              if (field && sorter.order) {
                props.onSort(
                  String(field),
                  sorter.order === 'descend' ? 'desc' : 'asc',
                );
              } else {
                props.onSort(
                  props.sort || 'name',
                  props.order === 'desc' ? 'asc' : 'desc',
                );
              }
            }
          }}
          columns={[
            {
              title: translate('ui.file_name'),
              dataIndex: 'name',
              width: LAYOUT.fileNameWidth,
              sorter: true,
              sortOrder:
                props.sort === 'name'
                  ? props.order === 'desc'
                    ? 'descend'
                    : 'ascend'
                  : null,
              render: (name: string, row) => {
                const normalizedPath = normalizeFavoritePath(row.path);
                const isFav =
                  row.isDir && Boolean(favoritePaths?.has(normalizedPath));
                const isShared = Boolean(row.shared);
                return (
                  <div className="file-identity">
                    <FileIcon entry={row} />
                    <div className="file-identity-text">
                      <Space size="small">
                        <Tooltip
                          title={
                            row.linkTarget
                              ? `${row.path} -> ${row.linkTarget}`
                              : row.path
                          }
                        >
                          <button
                            type="button"
                            className="file-name"
                            disabled={row.protected}
                            onClick={(event) => {
                              if (
                                !selecting &&
                                (row.isDir ||
                                  row.linkIsDir ||
                                  (!desktop && canPreviewFile(row))) &&
                                !event.ctrlKey &&
                                !event.metaKey &&
                                !event.shiftKey
                              ) {
                                event.stopPropagation();
                                onAction('open', [row]);
                              }
                            }}
                            onDoubleClick={() => {
                              if (!selecting && !row.isDir && !row.linkIsDir)
                                onAction('open', [row]);
                            }}
                          >
                            {name}
                            {row.isLink && row.linkTarget
                              ? ` -> ${row.linkTarget}`
                              : ''}
                          </button>
                        </Tooltip>
                        {row.protected && (
                          <Tag>{translate('ui.protected')}</Tag>
                        )}
                        {row.readOnly && (
                          <Tag>{translate('ui.file_read_only')}</Tag>
                        )}
                      </Space>
                      {props.search && (
                        <Typography.Text
                          className="file-result-path"
                          type="secondary"
                          ellipsis
                          title={row.path}
                        >
                          {row.path}
                        </Typography.Text>
                      )}
                      {row.match && (
                        <div className="file-content-match">
                          <Typography.Text type="secondary">
                            {translate('ui.file_match_line', row.match.line)}
                          </Typography.Text>
                          <Typography.Text
                            ellipsis
                            title={row.match.text}
                            className="file-content-match-text"
                          >
                            {row.match.text}
                          </Typography.Text>
                        </div>
                      )}
                    </div>
                    {!row.protected && (isFav || isShared) && (
                      <span
                        style={{
                          display: 'inline-flex',
                          alignItems: 'center',
                          gap: 2,
                          flexShrink: 0,
                          marginLeft: 'auto',
                        }}
                        onClick={(event) => event.stopPropagation()}
                        onDoubleClick={(event) => event.stopPropagation()}
                      >
                        {isFav && (
                          <Tooltip
                            title={translate(
                              'ui.collection_click_to_cancel_collection',
                            )}
                          >
                            <Button
                              type="text"
                              size="small"
                              aria-label={translate('ui.collected')}
                              style={{
                                width: 24,
                                height: 24,
                                padding: 0,
                                display: 'inline-flex',
                                alignItems: 'center',
                                justifyContent: 'center',
                                color: token.colorWarning,
                              }}
                              icon={
                                <Star
                                  size={14}
                                  strokeWidth={1.9}
                                  fill="currentColor"
                                />
                              }
                              onClick={(event) => {
                                event.stopPropagation();
                                onAction('favorite', [row]);
                              }}
                            />
                          </Tooltip>
                        )}
                        {isShared && (
                          <Tooltip
                            title={translate(
                              'ui.shared_click_management_sharing',
                            )}
                          >
                            <Button
                              type="text"
                              size="small"
                              aria-label={translate('ui.management_sharing')}
                              style={{
                                width: 24,
                                height: 24,
                                padding: 0,
                                display: 'inline-flex',
                                alignItems: 'center',
                                justifyContent: 'center',
                                color: token.colorPrimary,
                              }}
                              icon={<Share2 size={14} strokeWidth={1.9} />}
                              onClick={(event) => {
                                event.stopPropagation();
                                onAction('manage-share', [row]);
                              }}
                            />
                          </Tooltip>
                        )}
                      </span>
                    )}
                  </div>
                );
              },
            },
            {
              title: translate('ui.permissions_owners'),
              width: LAYOUT.filePermissionsWidth,
              responsive: ['md'],
              render: (_, row) => (
                <Tooltip title={translate('ui.user_group_2', row.group)}>
                  <Button
                    type="text"
                    size="small"
                    className="file-permissions"
                    disabled={row.protected || row.readOnly}
                    onClick={() => onAction('permissions', [row])}
                  >
                    <span className="file-mode">{row.mode}</span>
                    <span className="file-owner"> / {row.owner}</span>
                  </Button>
                </Tooltip>
              ),
            },
            {
              title: translate('ui.size'),
              dataIndex: 'size',
              width: LAYOUT.fileSizeWidth,
              align: 'right',
              sorter: true,
              sortOrder:
                props.sort === 'size'
                  ? props.order === 'desc'
                    ? 'descend'
                    : 'ascend'
                  : null,
              className: 'file-size',
              render: (size: number | null, row) =>
                row.isDir ? (
                  <DirectorySize entry={row} />
                ) : size === null ? (
                  '—'
                ) : (
                  formatSize(size)
                ),
            },
            {
              title: translate('ui.modified'),
              dataIndex: 'mtime',
              width: LAYOUT.fileTimeWidth,
              responsive: ['md'],
              sorter: true,
              sortOrder:
                props.sort === 'mtime'
                  ? props.order === 'desc'
                    ? 'descend'
                    : 'ascend'
                  : null,
              render: (_, row) => (
                <span className="file-time">{formatTime(row.modTime)}</span>
              ),
            },
            {
              title: translate('ui.notes'),
              key: 'remark',
              width: LAYOUT.fileRemarkWidth,
              responsive: ['lg'],
              render: (_, row) => (
                <FileRemark
                  key={`${row.path}-${row.remark}`}
                  entry={row}
                  onSaved={props.onRemarkSaved}
                />
              ),
            },
            {
              title: translate('ui.actions_2'),
              key: 'actions',
              className: 'file-row-actions',
              fixed: desktop ? 'right' : undefined,
              width: LAYOUT.fileActionsWidth,
              align: 'right',
              render: (_, row) => (
                <Dropdown
                  menu={menu([row])}
                  trigger={['click']}
                  disabled={row.protected}
                  onOpenChange={(open) => setMorePath(open ? row.path : null)}
                >
                  <Button
                    className="file-more"
                    type="link"
                    size="small"
                    disabled={row.protected}
                  >
                    {translate('ui.more')}
                  </Button>
                </Dropdown>
              ),
            },
          ]}
        />
      </div>
    </Dropdown>
  );
}
