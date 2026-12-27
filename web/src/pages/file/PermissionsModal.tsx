import { t as translate } from '../../i18n';
import { useState, type CSSProperties } from 'react';
import {
  Alert,
  Button,
  Checkbox,
  Input,
  Modal,
  Select,
  Space,
  Typography,
  Tabs,
  Spin,
  theme,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  files,
  fileProperties,
  type Batch,
  type FileEntry,
} from '../../api/file';
import { LAYOUT, SPACING } from '../../styles/tokens';
import PropertyInfo from './PropertyInfo';

export default function PermissionsModal({
  entry,
  initialTab = 'permissions',
  onClose,
  refresh,
}: {
  entry: FileEntry;
  initialTab?: 'general' | 'permissions';
  onClose: () => void;
  refresh: () => void;
}) {
  const { token } = theme.useToken();
  const client = useQueryClient();
  const [tab, setTab] = useState<string>(initialTab);
  const properties = useQuery({
    queryKey: ['file-properties', entry.path],
    queryFn: ({ signal }) => fileProperties(entry.path, false, signal),
    enabled: tab === 'general',
  });
  const details = useQuery({
    queryKey: ['file-properties', entry.path, 'details'],
    queryFn: ({ signal }) => fileProperties(entry.path, true, signal),
    enabled: tab === 'details',
  });

  const [mode, setMode] = useState(entry.mode.slice(-3));
  const [owner, setOwner] = useState(entry.owner);
  const [group, setGroup] = useState(entry.group);
  const [recursive, setRecursive] = useState(false);
  const [applied, setApplied] = useState<{
    mode: string | null;
    owner: string | null;
    group: string | null;
  }>({ mode: entry.mode.slice(-3), owner: entry.owner, group: entry.group });
  const [busy, setBusy] = useState(false);
  const [results, setResults] = useState<
    { action: string; success: boolean; message: string }[]
  >([]);
  const accounts = useQuery({
    queryKey: ['file-identities'],
    enabled: tab === 'permissions',
    queryFn: ({ signal }) =>
      files<{ users: { name: string; group: string }[]; groups: string[] }>(
        '/identities',
        { signal },
      ),
  });
  const value = Number.parseInt(mode, 8) || 0;
  const valid = /^[0-7]{3}$/.test(mode) && Boolean(owner && group);
  async function save() {
    if (!valid) return;
    setBusy(true);
    const messages: typeof results = [];
    try {
      for (const action of ['chmod', 'chown']) {
        if (
          !recursive &&
          (action === 'chmod'
            ? mode === applied.mode
            : owner === applied.owner && group === applied.group)
        )
          continue;
        try {
          const result = await files<Batch>(`/${action}`, {
            method: 'POST',
            silentError: true,
            data:
              action === 'chmod'
                ? { paths: [entry.path], mode: '0' + mode, recursive }
                : { paths: [entry.path], owner, group, recursive },
          });
          setApplied((current) =>
            action === 'chmod'
              ? { ...current, mode: result.failedCount ? null : mode }
              : {
                  ...current,
                  owner: result.failedCount ? null : owner,
                  group: result.failedCount ? null : group,
                },
          );
          messages.push({
            action,
            success: result.failedCount === 0,
            message: translate(
              'ui.success_failure',
              result.successCount,
              result.failedCount,
              result.failedCount
                ? '；' +
                    result.results
                      .filter((row) => row.code)
                      .map((row) => `${row.target}: ${row.msg}`)
                      .join('；')
                : '',
            ),
          });
        } catch (error) {
          setApplied((current) =>
            action === 'chmod'
              ? { ...current, mode: null }
              : { ...current, owner: null, group: null },
          );
          messages.push({
            action,
            success: false,
            message:
              error instanceof Error
                ? error.message
                : translate('ui.application_failed_2'),
          });
        }
      }
      setResults(
        messages.length
          ? messages
          : [
              {
                action: translate('ui.settings_2'),
                success: true,
                message: translate(
                  'ui.permissions_owners_and_user_groups_remain_unchanged',
                ),
              },
            ],
      );
      refresh();
      void client.invalidateQueries({
        queryKey: ['file-properties', entry.path],
      });
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      title={translate('ui.file_properties', entry.name)}
      open
      width={LAYOUT.formMaxWidth}
      onCancel={onClose}
      footer={null}
    >
      <div
        style={
          {
            '--permission-gap': `${SPACING.lg}px`,
            '--permission-small-gap': `${SPACING.sm}px`,
            '--permission-border': token.colorBorder,
            '--permission-muted': token.colorTextSecondary,
            '--permission-radius': `${token.borderRadius}px`,
            '--permission-mode-width': `${LAYOUT.filePermissionModeWidth}px`,
            '--permission-owner-width': `${LAYOUT.filePermissionOwnerWidth}px`,
          } as CSSProperties
        }
      >
        <Tabs
          type="card"
          activeKey={tab}
          onChange={setTab}
          items={[
            { key: 'general', label: translate('ui.general') },
            { key: 'details', label: translate('ui.details_3') },
            ...(entry.readOnly
              ? []
              : [{ key: 'permissions', label: translate('ui.permissions_2') }]),
          ]}
        />
        {tab !== 'permissions' && (
          <>
            {(tab === 'details' ? details.error : properties.error) && (
              <Alert
                type="error"
                message={
                  (tab === 'details' ? details.error : properties.error)
                    ?.message
                }
              />
            )}
            <Spin
              spinning={
                tab === 'details' ? details.isFetching : properties.isFetching
              }
            >
              <PropertyInfo
                data={
                  tab === 'details'
                    ? details.data || properties.data
                    : properties.data
                }
                entry={entry}
                details={tab === 'details'}
              />
            </Spin>
          </>
        )}
        {tab === 'permissions' && (
          <>
            <Typography.Paragraph
              type="secondary"
              ellipsis={{ tooltip: entry.path }}
            >
              {entry.path}
            </Typography.Paragraph>
            <div className="file-permissions-grid">
              {[
                translate('ui.owner'),
                translate('ui.user_group'),
                translate('ui.public'),
              ].map((label, index) => (
                <fieldset key={label}>
                  <legend>{label}</legend>
                  <Space direction="vertical" size="middle">
                    {[4, 2, 1].map((bit, i) => (
                      <Checkbox
                        key={bit}
                        checked={Boolean(value & (bit << ((2 - index) * 3)))}
                        disabled={busy}
                        onChange={(event) => {
                          const mask = bit << ((2 - index) * 3);
                          setMode(
                            (event.target.checked
                              ? value | mask
                              : value & ~mask
                            )
                              .toString(8)
                              .padStart(3, '0'),
                          );
                        }}
                      >
                        {
                          [
                            translate('ui.read'),
                            translate('ui.write'),
                            translate('ui.implementation'),
                          ][i]
                        }
                      </Checkbox>
                    ))}
                  </Space>
                </fieldset>
              ))}
            </div>
            <div className="file-permissions-apply">
              <Input
                aria-label={translate('ui.number_permissions')}
                className="file-permissions-mode"
                value={mode}
                maxLength={3}
                disabled={busy}
                status={/^[0-7]{3}$/.test(mode) ? '' : 'error'}
                onChange={(event) => setMode(event.target.value)}
              />
              <Typography.Text>
                {translate('ui.permissions_owner')}
              </Typography.Text>
              <Select
                aria-label={translate('ui.document_owner')}
                className="file-permissions-owner"
                value={owner}
                showSearch
                loading={accounts.isFetching}
                disabled={busy}
                options={Array.from(
                  new Set([
                    owner,
                    ...(accounts.data?.users.map((user) => user.name) ?? []),
                  ]),
                ).map((name) => ({ value: name, label: name }))}
                onChange={(name) => {
                  setOwner(name);
                  const primaryGroup = accounts.data?.users.find(
                    (user) => user.name === name,
                  )?.group;
                  if (primaryGroup) setGroup(primaryGroup);
                }}
              />
              {entry.isDir && (
                <Checkbox
                  checked={recursive}
                  disabled={busy}
                  onChange={(event) => setRecursive(event.target.checked)}
                >
                  {translate('ui.apply_to_subdirectories')}
                </Checkbox>
              )}
              <Button
                type="primary"
                loading={busy}
                disabled={!valid}
                onClick={() => void save()}
              >
                {translate('ui.apply_2')}
              </Button>
            </div>
            {accounts.error && (
              <Alert
                type="error"
                message={translate('ui.system_account_list_loaded_failed')}
                action={
                  <Button size="small" onClick={() => void accounts.refetch()}>
                    {translate('ui.retry')}
                  </Button>
                }
              />
            )}
            {recursive && (
              <Typography.Paragraph type="secondary">
                {translate(
                  'ui.the_selected_permissions_owners_and_user_groups_will',
                )}
              </Typography.Paragraph>
            )}
            {results.map((result) => (
              <Alert
                key={result.action}
                type={result.success ? 'success' : 'error'}
                message={`${result.action === 'chmod' ? translate('ui.permissions_2') : result.action === 'chown' ? translate('ui.owner_user_group') : result.action}：${result.message}`}
              />
            ))}
          </>
        )}
      </div>
    </Modal>
  );
}
