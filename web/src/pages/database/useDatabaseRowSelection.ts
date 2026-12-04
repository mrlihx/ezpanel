import { useState, type Key, type SetStateAction } from 'react';

export function useDatabaseRowSelection<Row>(
  rows: Row[],
  rowKey: (row: Row) => Key,
) {
  const [selection, setSelection] = useState<{ keys: Key[]; rows: Row[] }>({
    keys: [],
    rows: [],
  });
  const current = new Map(
    [...selection.rows, ...rows].map((row) => [rowKey(row), row]),
  );
  return {
    selected: selection.keys,
    selectedRows: selection.keys.flatMap((key) =>
      current.has(key) ? [current.get(key)!] : [],
    ),
    setSelected(next: SetStateAction<Key[]>) {
      setSelection((previous) => {
        const keys = typeof next === 'function' ? next(previous.keys) : next;
        const known = new Map(
          [...previous.rows, ...rows].map((row) => [rowKey(row), row]),
        );
        return {
          keys,
          rows: keys.flatMap((key) =>
            known.has(key) ? [known.get(key)!] : [],
          ),
        };
      });
    },
  };
}
