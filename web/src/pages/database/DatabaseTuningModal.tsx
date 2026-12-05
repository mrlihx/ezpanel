import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  Button,
  Descriptions,
  Modal,
  Segmented,
  Skeleton,
  Space,
  Table,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import { databaseDiagnostics, type DatabaseTuning } from '../../api/database';
import { formatSize } from '../../utils/format';

export default function DatabaseTuningModal({
  engine,
  id,
  name,
  current,
  redisUsed,
  onApply,
}: {
  engine: string;
  id: string;
  name?: string;
  current: Record<string, string>;
  redisUsed?: string;
  onApply: (values: Record<string, string>) => Promise<unknown>;
}) {
  const [open, setOpen] = useState(false);
  const [selected, setSelected] =
    useState<DatabaseTuning['profiles'][number]['id']>('conservative');
  const [saving, setSaving] = useState(false);
  const query = useQuery({
    queryKey: ['database-instance', engine, id, 'tuning'],
    queryFn: ({ signal }) =>
      databaseDiagnostics<DatabaseTuning>(engine, id, 'tuning', signal),
    enabled: open,
    staleTime: 0,
    retry: false,
  });
  const profiles = query.data?.profiles ?? [];
  const profile =
    profiles.find((entry) => entry.id === selected) ?? profiles[0];
  const values = profile?.values ?? {};
  const used = Number(redisUsed);
  const redis = engine === 'redis';
  const redisUnavailable = redis && (!redisUsed || !Number.isFinite(used));
  const redisLowLimit = redis && Number(values.maxmemory) < used * 1.2;
  const error = redisUnavailable
    ? translate('ui.apply_the_template_only_when_redis_is_started')
    : redisLowLimit
      ? translate('ui.it_is_proposed_that_the_ceiling_be_below')
      : undefined;
  const changes = Object.fromEntries(
    Object.entries(values).filter(([key, next]) => current[key] !== next),
  );

  async function apply() {
    setSaving(true);
    try {
      await onApply(changes);
      setOpen(false);
    } catch {
      // 请求错误由统一 API 提示。
    } finally {
      setSaving(false);
    }
  }

  return (
    <>
      <Button onClick={() => setOpen(true)}>
        {translate('ui.one_click_to_one')}
      </Button>
      <Modal
        open={open}
        title={translate('ui.performance_improvements', name ?? id)}
        okText={translate('ui.apply_templates_and_save_them')}
        confirmLoading={saving}
        okButtonProps={{
          disabled:
            query.isFetching ||
            !!query.error ||
            !!error ||
            !Object.keys(changes).length,
        }}
        onOk={() => void apply()}
        onCancel={() => setOpen(false)}
      >
        <Space direction="vertical" style={{ width: '100%' }}>
          {query.isPending && <Skeleton active />}
          {query.error && (
            <Alert
              type="error"
              showIcon
              message={query.error.message}
              action={
                <Button size="small" onClick={() => void query.refetch()}>
                  {translate('ui.retry')}
                </Button>
              }
            />
          )}
          {query.data && (
            <>
              <Descriptions
                size="small"
                column={1}
                items={[
                  {
                    label: translate('ui.host_memory'),
                    children: formatSize(query.data.hostMemory),
                  },
                  {
                    label: translate('ui.current_available_memory'),
                    children: formatSize(query.data.available),
                  },
                  {
                    label: translate('ui.containment_memory_limits'),
                    children: query.data.instanceLimit
                      ? formatSize(query.data.instanceLimit)
                      : translate('ui.not_separately_set'),
                  },
                  ...(redis && !redisUnavailable
                    ? [
                        {
                          label: translate('ui.redis_is_currently_used'),
                          children: formatSize(used),
                        },
                      ]
                    : []),
                ]}
              />
              {profiles.length ? (
                <>
                  <Segmented
                    aria-label={translate('ui.embedding_templates')}
                    value={profile.id}
                    options={profiles.map(({ id }) => ({
                      label:
                        id === 'conservative'
                          ? translate('ui.conservative')
                          : translate('ui.balance'),
                      value: id,
                    }))}
                    onChange={setSelected}
                  />
                  <Table
                    size="small"
                    rowKey="key"
                    pagination={false}
                    dataSource={Object.entries(values).map(([key, next]) => ({
                      key,
                      next,
                    }))}
                    columns={[
                      {
                        title: translate('ui.parameters'),
                        dataIndex: 'key',
                        render: (key: string) => <code>{key}</code>,
                      },
                      {
                        title: translate('ui.current_configuration'),
                        render: (_, row) => {
                          const raw = current[row.key];
                          if (raw === undefined) return '—';
                          return /^\d+$/.test(raw)
                            ? formatSize(Number(raw))
                            : raw;
                        },
                      },
                      {
                        title: translate('ui.recommendations'),
                        dataIndex: 'next',
                        render: (next: string) => formatSize(Number(next)),
                      },
                    ]}
                    scroll={{ x: 420 }}
                  />
                  {error ? (
                    <Alert type="warning" showIcon message={error} />
                  ) : (
                    <Alert
                      type="info"
                      showIcon
                      message={translate(
                        'ui.saves_after_application_when_this_instance_is_next',
                        redis
                          ? translate(
                              'ui.existing_memory_phase_out_strategies_will_be_retained',
                            )
                          : '',
                      )}
                    />
                  )}
                </>
              ) : (
                <Alert
                  type="warning"
                  showIcon
                  message={translate(
                    'ui.there_is_too_little_available_memory_to_generate',
                  )}
                />
              )}
            </>
          )}
        </Space>
      </Modal>
    </>
  );
}
