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
      void message.warning('每批最多操作 100 个数据库');
      return;
    }
    const deleting = action === 'delete';
    const title = deleting ? '删除' : '备份';
    modal.confirm({
      title: `${title}选中的 ${targets.length} 个数据库？`,
      content: (
        <>
          <div>
            {deleting ? deleteNotice : '备份将依次保存到各数据库的备份列表。'}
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
                reason: error instanceof Error ? error.message : '操作失败',
              });
            }
          }
          select(failed.map(({ key }) => key));
          onChanged(action, completed);
          if (failed.length) {
            modal.warning({
              title: `批量${title}完成，成功 ${targets.length - failed.length} 项，失败 ${failed.length} 项`,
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
            void message.success(`已${title} ${targets.length} 个数据库`);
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
          aria-label="批量操作类型"
          style={{ width: 144 }}
          value={action}
          disabled={busy}
          onChange={setAction}
          options={[
            { value: 'backup', label: '备份数据库' },
            { value: 'delete', label: '删除数据库' },
          ]}
        />
        <Button disabled={!targets.length || busy} onClick={confirm}>
          批量操作（已选{targets.length}项）
        </Button>
      </Flex>
    ),
  };
}
