import { t as translate } from '../../i18n';
import { useState, type Key } from 'react';
import { App, Button, Flex, Select } from 'antd';
import { useDatabaseRowSelection } from './useDatabaseRowSelection';
import DatabaseSelectAll from './DatabaseSelectAll';
import { SPACING } from '../../styles/tokens';

type BatchAction = 'backup' | 'delete';

export function useDatabaseBatchActions<Row extends object>({
  rows,
  rowKey,
  describe,
  deleteNotice,
  operate,
  onChanged,
  serverPagination,
}: {
  rows: Row[];
  rowKey: (row: Row) => Key;
  describe: (row: Row) => string;
  deleteNotice: string;
  operate: (row: Row, action: BatchAction) => Promise<unknown>;
  onChanged: (action: BatchAction, completed: Key[]) => void;
  serverPagination: {
    current: number;
    pageSize: number;
    total?: number;
    onChange: (page: number, size: number) => void;
  };
}) {
  const { message, modal } = App.useApp();
  const {
    selected,
    selectedRows: targets,
    setSelected: select,
  } = useDatabaseRowSelection(rows, rowKey);
  const [action, setAction] = useState<BatchAction>('backup');
  const [busy, setBusy] = useState(false);
  const pageKeys = rows.map(rowKey);

  function confirm() {
    if (targets.length > 100) {
      void message.warning(translate('ui.maximum_100_databases_per_batch'));
      return;
    }
    const deleting = action === 'delete';
    const title = deleting
      ? translate('ui.delete_3')
      : translate('ui.backup_2');
    modal.confirm({
      title: translate('ui.selected_a_database', title, targets.length),
      content: (
        <>
          <div>
            {deleting
              ? deleteNotice
              : translate('ui.backup_is_saved_in_turn_to_the_backup')}
          </div>
          <ul
            style={{
              maxHeight: 180,
              overflow: 'auto',
              overflowWrap: 'anywhere',
            }}
          >
            {targets.map((row) => (
              <li key={rowKey(row)}>{describe(row)}</li>
            ))}
          </ul>
        </>
      ),
      okText: title,
      okButtonProps: { danger: deleting },
      onOk: async () => {
        setBusy(true);
        const failed: { key: Key; label: string; reason: string }[] = [];
        const completed: Key[] = [];
        try {
          for (const row of targets) {
            try {
              await operate(row, action);
              completed.push(rowKey(row));
            } catch (error) {
              failed.push({
                key: rowKey(row),
                label: describe(row),
                reason:
                  error instanceof Error
                    ? error.message
                    : translate('ui.operation_failed'),
              });
            }
          }
          select(failed.map(({ key }) => key));
          onChanged(action, completed);
          if (failed.length) {
            modal.warning({
              title: translate(
                'ui.batch_done_success_item_failed_item',
                title,
                targets.length - failed.length,
                failed.length,
              ),
              content: (
                <ul
                  style={{
                    maxHeight: 240,
                    overflow: 'auto',
                    overflowWrap: 'anywhere',
                  }}
                >
                  {failed.map(({ key, label, reason }) => (
                    <li key={key}>
                      {label}：{reason}
                    </li>
                  ))}
                </ul>
              ),
            });
          } else {
            void message.success(
              translate('ui.already_databases', title, targets.length),
            );
          }
        } finally {
          setBusy(false);
        }
      },
    });
  }

  return {
    reset() {
      select([]);
      serverPagination.onChange(1, serverPagination.pageSize);
    },
    rowSelection: {
      selectedRowKeys: selected,
      onChange: select,
      preserveSelectedRowKeys: true,
      getCheckboxProps: () => ({ disabled: busy }),
    },
    pagination: { ...serverPagination, showSizeChanger: true },
    footer: () => (
      <Flex align="center" gap={SPACING.md} wrap>
        <DatabaseSelectAll
          pageKeys={pageKeys}
          selected={selected}
          onChange={select}
          disabled={busy}
        />
        <Select
          aria-label={translate('ui.batch_operations_type')}
          style={{ width: 144 }}
          value={action}
          disabled={busy}
          onChange={setAction}
          options={[
            { value: 'backup', label: translate('ui.backup_database') },
            { value: 'delete', label: translate('ui.delete_database') },
          ]}
        />
        <Button disabled={!targets.length || busy} onClick={confirm}>
          {translate('ui.batch_operations_selected')}
          {targets.length}
          {translate('ui.item_4')}
        </Button>
      </Flex>
    ),
  };
}
