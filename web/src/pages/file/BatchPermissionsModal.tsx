import { t as translate } from '../../i18n';
import { t } from '../../i18n';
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
  theme,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import ContentSizedTable from '../../components/ContentSizedTable';
import { files, type Batch, type FileEntry } from '../../api/file';
import { LAYOUT, SPACING } from '../../styles/tokens';

export default function BatchPermissionsModal({
  entries,
  onClose,
  refresh,
}: {
  entries: FileEntry[];
  onClose: () => void;
  refresh: () => void;
}) {
  const { token } = theme.useToken();
  const [mode, setMode] = useState('755'),
    [owner, setOwner] = useState<string>(),
    [changeOwner, setChangeOwner] = useState(false),
    [recursive, setRecursive] = useState(false),
    [busy, setBusy] = useState(false);
  const [results, setResults] = useState<
    { key: string; target: string; action: string; code: number; msg: string }[]
  >([]);
  const accounts = useQuery({
    queryKey: ['file-identities'],
    queryFn: () =>
      files<{ users: { name: string; group: string }[] }>('/identities'),
    enabled: changeOwner,
  });
  const value = Number.parseInt(mode, 8) || 0;
  return (
    <Modal
      open
      title={translate('ui.batch_permission_settings_item', entries.length)}
      width={LAYOUT.shellWidth}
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
        <Typography.Paragraph
          ellipsis={{
            rows: 2,
            tooltip: entries.map((entry) => entry.path).join('；'),
          }}
        >
          {entries.map((entry) => entry.name).join('、')}
        </Typography.Paragraph>
        {entries.length > 100 && (
          <Alert
            type="warning"
            message={translate('ui.sets_a_single_maximum_of_100_items_and')}
          />
        )}
        <div className="file-permissions-grid">
          {[
            translate('ui.owner'),
            translate('ui.user_group'),
            translate('ui.public'),
          ].map((label, index) => (
            <fieldset key={label}>
              <legend>{label}</legend>
              <Space direction="vertical">
                {[4, 2, 1].map((bit, i) => (
                  <Checkbox
                    key={bit}
                    disabled={busy}
                    checked={!!(value & (bit << ((2 - index) * 3)))}
                    onChange={(event) => {
                      const mask = bit << ((2 - index) * 3);
                      setMode(
                        (event.target.checked ? value | mask : value & ~mask)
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
            aria-label={translate('ui.batch_number_permissions')}
            className="file-permissions-mode"
            value={mode}
            maxLength={3}
            disabled={busy}
            onChange={(event) => setMode(event.target.value)}
          />
          <Checkbox
            checked={changeOwner}
            disabled={busy}
            onChange={(event) => setChangeOwner(event.target.checked)}
          >
            {translate('ui.modify_owner_simultaneously')}
          </Checkbox>
          {changeOwner && (
            <Select
              aria-label={translate('ui.batch_owner')}
              className="file-permissions-owner"
              value={owner}
              placeholder={translate('ui.please_select_the_owner')}
              showSearch
              disabled={busy}
              loading={accounts.isFetching}
              options={accounts.data?.users.map((user) => ({
                value: user.name,
                label: user.name,
              }))}
              onChange={setOwner}
            />
          )}
          {entries.some((entry) => entry.isDir) && (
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
            disabled={
              !/^[0-7]{3}$/.test(mode) ||
              entries.length > 100 ||
              (changeOwner && !owner)
            }
            onClick={async () => {
              setBusy(true);
              const output: typeof results = [];
              try {
                for (const action of changeOwner
                  ? ['chmod', 'chown']
                  : ['chmod']) {
                  try {
                    const result = await files<Batch>(`/${action}`, {
                      method: 'POST',
                      silentError: true,
                      data:
                        action === 'chmod'
                          ? {
                              paths: entries.map((entry) => entry.path),
                              mode: '0' + mode,
                              recursive,
                            }
                          : {
                              paths: entries.map((entry) => entry.path),
                              owner,
                              group: accounts.data?.users.find(
                                (user) => user.name === owner,
                              )?.group,
                              recursive,
                            },
                    });
                    output.push(
                      ...result.results.map((row) => ({
                        ...row,
                        key: action + row.target,
                        action:
                          action === 'chmod'
                            ? t('ui.permissions_2')
                            : t('ui.owner'),
                      })),
                    );
                  } catch (error) {
                    output.push({
                      key: action,
                      target: t('ui.selected_files'),
                      action:
                        action === 'chmod'
                          ? t('ui.permissions_2')
                          : t('ui.owner'),
                      code: 1,
                      msg:
                        error instanceof Error
                          ? error.message
                          : t('ui.could_not_apply_settings'),
                    });
                  }
                }
                setResults(output);
                refresh();
              } finally {
                setBusy(false);
              }
            }}
          >
            {translate('ui.apply_2')}
          </Button>
        </div>
        {accounts.error && (
          <Alert type="error" message={accounts.error.message} />
        )}
        {results.length > 0 && (
          <ContentSizedTable
            legacySizing
            fillColumn="target"
            size="small"
            rowKey="key"
            scroll={{ y: 260 }}
            pagination={false}
            dataSource={results}
            columns={[
              {
                title: translate('ui.files'),
                dataIndex: 'target',
                ellipsis: true,
              },
              {
                title: translate('ui.actions_2'),
                dataIndex: 'action',
                width: 90,
              },
              {
                title: translate('ui.result'),
                render: (_, row) => (
                  <Typography.Text type={row.code ? 'danger' : 'success'}>
                    {row.msg}
                  </Typography.Text>
                ),
              },
            ]}
          />
        )}
      </div>
    </Modal>
  );
}
