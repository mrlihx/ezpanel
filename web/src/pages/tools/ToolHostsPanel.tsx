import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { Button, Skeleton, Space, Typography } from 'antd';
import { LAYOUT } from '../../styles/tokens';
import { lazy, Suspense } from 'react';
import type { ToolboxPageState } from './index';
const CodeEditor = lazy(() => import('../../components/CodeEditor'));

export default function ToolHostsPanel({
  busy,
  confirm,
  hosts,
  hostsDraft,
  save,
  setHostsDraft,
}: Pick<
  ToolboxPageState,
  'busy' | 'confirm' | 'hosts' | 'hostsDraft' | 'save' | 'setHostsDraft'
>) {
  return (
    <>
      {hosts.data && (
        <>
          <Typography.Text code>{hosts.data.path}</Typography.Text>
          <div
            style={{
              height: LAYOUT.configEditorHeight,
              width: '100%',
            }}
          >
            <Suspense fallback={<Skeleton active />}>
              <CodeEditor
                path="/etc/hosts"
                value={hostsDraft ?? hosts.data.content}
                onChange={setHostsDraft}
              />
            </Suspense>
          </div>
          <Space>
            <Button
              type="primary"
              loading={busy}
              disabled={
                hostsDraft === undefined || hostsDraft === hosts.data.content
              }
              onClick={() =>
                void save('hosts', {
                  content: hostsDraft,
                  revision: hosts.data!.revision,
                })
              }
            >
              {translate('ui.save_2')}
            </Button>
            <Button
              onClick={() =>
                confirm(
                  t('ui.reload_hosts'),
                  t('ui.unsaved_changes_will_be_discarded'),
                  async () => {
                    setHostsDraft(undefined);
                    await hosts.refetch();
                  },
                )
              }
            >
              {translate('ui.reload')}
            </Button>
          </Space>
        </>
      )}
    </>
  );
}
