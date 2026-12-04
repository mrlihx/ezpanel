import type { QueryClient, QueryKey } from '@tanstack/react-query';

export async function removeCachedRows<Row = { id: string | number }>(
  client: QueryClient,
  queryKey: QueryKey,
  matches: (row: Row) => boolean,
  field: 'list' | 'items' | 'entries' = 'list',
) {
  const filters = { queryKey };
  await client.cancelQueries(filters);
  client.setQueriesData<
    Row[] | { list?: Row[]; items?: Row[]; entries?: Row[]; total?: number }
  >(filters, (data) => {
    const rows = Array.isArray(data) ? data : data?.[field];
    if (!rows) return data;
    const remaining = rows.filter((row) => !matches(row));
    if (remaining.length === rows.length) return data;
    if (Array.isArray(data)) return remaining;
    return {
      ...data,
      [field]: remaining,
      ...(data?.total === undefined
        ? {}
        : { total: Math.max(0, data.total - rows.length + remaining.length) }),
    };
  });
  await client.invalidateQueries({ ...filters, refetchType: 'none' });
}
