import { t as translate } from '../../i18n';
import { Button, Dropdown, Space, Typography } from 'antd';
import {
  ClipboardPaste,
  Copy,
  Ellipsis,
  FileArchive,
  GitCompare,
  Scissors,
  Trash2,
  X,
} from 'lucide-react';
import type { Clipboard } from './FileBrowser';
import type { FileAction, FilePluginAction } from './FileList';

export default function FileBatchToolbar({
  count,
  canDiff,
  archiveAction,
  mobileSelect,
  allSelected,
  canSelect,
  clipboard,
  onSelectAll,
  onClear,
  onAction,
  pluginActions,
  onPlugin,
  onPaste,
  onClearClipboard,
}: {
  count: number;
  canDiff?: boolean;
  archiveAction: 'compress' | 'extract';
  mobileSelect: boolean;
  allSelected: boolean;
  canSelect: boolean;
  clipboard: Clipboard;
  onSelectAll: () => void;
  onClear: () => void;
  onAction: (action: FileAction) => void;
  pluginActions: FilePluginAction[];
  onPlugin: (id: string) => void;
  onPaste: () => void;
  onClearClipboard: () => void;
}) {
  const selecting = count > 0 || mobileSelect;
  const archiveLabel =
    archiveAction === 'extract'
      ? translate('ui.unpressure')
      : translate('ui.compression');
  return (
    <div
      className="file-toolbar-selection"
      aria-label={translate('ui.file_batch_operations')}
    >
      {selecting && (
        <div className="file-batch-files">
          <div className="file-batch-header">
            <Typography.Text className="file-selection-count" role="status">
              {translate('ui.selected')}
              <strong>{count}</strong>
              {translate('ui.item')}
            </Typography.Text>
            <Space size={4} className="file-batch-mobile-controls">
              <Button
                size="small"
                type="text"
                disabled={!canSelect}
                onClick={onSelectAll}
              >
                {allSelected
                  ? translate('ui.deselect_all')
                  : translate('ui.select_all_pages')}
              </Button>
              <Button size="small" type="link" onClick={onClear}>
                {translate('ui.completed')}
              </Button>
            </Space>
          </div>
          <div className="file-batch-actions">
            {canDiff && (
              <Button
                size="small"
                icon={<GitCompare size={14} />}
                onClick={() => onAction('diff')}
              >
                {translate('ui.file_comparison')}
              </Button>
            )}
            <Button
              size="small"
              disabled={!count}
              icon={<Copy size={14} />}
              onClick={() => onAction('copy')}
            >
              {translate('ui.copy_2')}
            </Button>
            <Button
              size="small"
              disabled={!count}
              icon={<Scissors size={14} />}
              onClick={() => onAction('move')}
            >
              {translate('ui.cut')}
            </Button>
            <Button
              size="small"
              disabled={!count}
              className="file-batch-desktop-action"
              icon={<FileArchive size={14} />}
              onClick={() => onAction(archiveAction)}
            >
              {archiveLabel}
            </Button>
            <Button
              size="small"
              danger
              disabled={!count}
              icon={<Trash2 size={14} />}
              onClick={() => onAction('delete')}
            >
              {translate('ui.delete_3')}
            </Button>
            <div className="file-batch-mobile-controls">
              <Dropdown
                trigger={['click']}
                disabled={!count}
                menu={{
                  items: [
                    { key: archiveAction, label: archiveLabel },
                    {
                      key: 'permissions',
                      label: translate('ui.permissions_2'),
                    },
                  ],
                  onClick: ({ key }) => onAction(key as FileAction),
                }}
              >
                <Button
                  size="small"
                  icon={<Ellipsis size={14} />}
                  disabled={!count}
                >
                  {translate('ui.more')}
                </Button>
              </Dropdown>
            </div>
            <Button
              size="small"
              type="text"
              className="file-batch-desktop-action"
              onClick={onClear}
            >
              {translate('ui.unselect')}
            </Button>
            {count > 0 && pluginActions.length > 0 && (
              <Dropdown
                trigger={['click']}
                menu={{
                  items: pluginActions.map((action) => ({
                    key: action.id,
                    label: action.title,
                  })),
                  onClick: ({ key }) => onPlugin(key),
                }}
              >
                <Button size="small">
                  {translate('ui.plugin_operations')}
                </Button>
              </Dropdown>
            )}
          </div>
        </div>
      )}
      {clipboard && (
        <div className="file-batch-clipboard">
          <Typography.Text type="secondary">
            {translate('ui.wait')}
            {clipboard.type === 'copy'
              ? translate('ui.copy_2')
              : translate('ui.move')}{' '}
            {clipboard.paths.length}
            {translate('ui.item')}
          </Typography.Text>
          <Button
            size="small"
            icon={<ClipboardPaste size={14} />}
            onClick={onPaste}
          >
            {translate('ui.paste_here')}
          </Button>
          <Button
            type="text"
            size="small"
            aria-label={translate('ui.empty_clipboard')}
            icon={<X size={14} />}
            onClick={onClearClipboard}
          />
        </div>
      )}
    </div>
  );
}
