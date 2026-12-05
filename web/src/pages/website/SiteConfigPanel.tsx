import { t as translate } from '../../i18n';
import { Alert, Button, Spin } from 'antd';
import { lazy, Suspense } from 'react';

import type { SiteSettingsState } from './SiteSettingsContent';
const errorText = (e: unknown) =>
  e instanceof Error ? e.message : translate('ui.request_failed');
const CodeEditor = lazy(() => import('../../components/CodeEditor'));

export default function SiteConfigPanel({
  config,
  id,
}: Pick<SiteSettingsState, 'config' | 'id'>) {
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
    <div style={{ flex: 1, minHeight: 0, height: '100%' }}>
      <Suspense fallback={<Spin />}>
        <CodeEditor
          path={`panel-${id}.conf`}
          value={config.data?.content ?? ''}
          readOnly
        />
      </Suspense>
    </div>
  );
}
