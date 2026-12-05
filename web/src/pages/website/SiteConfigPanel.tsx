import { t as translate } from '../../i18n';
import { Alert, App, Button, Flex, Spin, Typography } from 'antd';
import { lazy, Suspense, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { saveSiteConfig, type SiteConfigChange } from '../../api/website';

import type { SiteSettingsState } from './SiteSettingsContent';
const errorText = (e: unknown) =>
  e instanceof Error ? e.message : translate('ui.request_failed');
const CodeEditor = lazy(() => import('../../components/CodeEditor'));

export default function SiteConfigPanel({
  config,
  id,
  manageable,
  pending,
  setPending,
}: Pick<
  SiteSettingsState,
  'config' | 'id' | 'manageable' | 'pending' | 'setPending'
>) {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const [draft, setDraft] = useState<{ revision: string; content: string }>();
  const [error, setError] = useState('');
  const data = config.data;
  const editable = manageable && data?.editable;
  const dirty = draft !== undefined && draft.content !== data?.content;
  const save = async (change: SiteConfigChange) => {
    setPending(true);
    setError('');
    try {
      const saved = await saveSiteConfig(id, change);
      client.setQueryData(['website-config', id], saved);
      setDraft(undefined);
      void message.success(
        translate('ui.website_openresty_configuration_saved'),
      );
    } catch (err) {
      setError(errorText(err));
    } finally {
      setPending(false);
    }
  };

  return config.isPending ? (
    <Spin />
  ) : config.isError && !config.data ? (
    <Alert
      type="error"
      message={errorText(config.error)}
      action={
        <Button onClick={() => void config.refetch()}>
          {translate('ui.retry')}
        </Button>
      }
    />
  ) : (
    <div className="website-settings-fill-panel">
      {data?.manual && (
        <Alert
          type="info"
          showIcon
          message={translate(
            editable
              ? 'ui.website_manual_configuration_active'
              : 'ui.website_manual_configuration_preview',
          )}
        />
      )}
      {error && <Alert type="error" showIcon message={error} />}
      <Flex gap={8} wrap justify="space-between" align="center">
        <Typography.Text type="secondary">
          {translate(
            editable
              ? 'ui.website_configuration_validated_when_saving'
              : 'ui.website_configuration_admin_edit_only',
          )}
        </Typography.Text>
        <Flex gap={8} wrap>
          <Button
            disabled={pending}
            loading={config.isFetching}
            onClick={() => {
              setDraft(undefined);
              setError('');
              void config.refetch();
            }}
          >
            {translate('ui.refresh_2')}
          </Button>
          {data && editable && (
            <>
              {data.manual && (
                <Button
                  disabled={pending}
                  onClick={() =>
                    modal.confirm({
                      title: translate(
                        'ui.website_restore_managed_configuration',
                      ),
                      content: translate(
                        'ui.website_restore_managed_configuration_confirm',
                      ),
                      onOk: () =>
                        save({ reset: true, revision: data.revision }),
                    })
                  }
                >
                  {translate('ui.website_restore_managed_configuration')}
                </Button>
              )}
              <Button
                type="primary"
                disabled={!dirty}
                loading={pending}
                onClick={() => {
                  if (draft) void save(draft);
                }}
              >
                {translate('ui.save_configuration')}
              </Button>
            </>
          )}
        </Flex>
      </Flex>
      <div className="website-log-box-fill">
        <Suspense fallback={<Spin />}>
          <CodeEditor
            path={`panel-${id}.conf`}
            language="nginx"
            value={draft?.content ?? data?.content ?? ''}
            onChange={(content) => {
              if (data && editable && !pending) {
                setDraft((previous) => ({
                  revision: previous?.revision ?? data.revision,
                  content,
                }));
              }
            }}
            readOnly={!editable || pending}
          />
        </Suspense>
      </div>
    </div>
  );
}
