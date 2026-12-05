import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { Alert, Button, Select, Space, Tabs, Typography } from 'antd';
import { LAYOUT } from '../../styles/tokens';
import { testMirrors, type MirrorResult } from '../../api/toolbox';
import ContentSizedTable from '../../components/ContentSizedTable';
import { formatSize } from '../../utils/format';
import type { ToolboxPageState } from './index';

export default function ToolMirrorsPanel({
  busy,
  confirm,
  currentMirror,
  mirrorAddresses,
  mirrorKind,
  mirrorNotice,
  mirrorRows,
  mirrors,
  save,
  selectedMirror,
  setBusy,
  setMirrorKind,
  setMirrorNotice,
  setMirrorRows,
}: Pick<
  ToolboxPageState,
  | 'busy'
  | 'confirm'
  | 'currentMirror'
  | 'mirrorAddresses'
  | 'mirrorKind'
  | 'mirrorNotice'
  | 'mirrorRows'
  | 'mirrors'
  | 'save'
  | 'selectedMirror'
  | 'setBusy'
  | 'setMirrorKind'
  | 'setMirrorNotice'
  | 'setMirrorRows'
>) {
  return (
    <>
      {mirrors.data && (
        <>
          <Tabs
            activeKey={mirrorKind}
            onChange={(v) => {
              setMirrorKind(v);
              setMirrorRows(undefined);
              setMirrorNotice('');
            }}
            items={[
              { key: 'apt', label: 'Yum/Apt' },
              { key: 'pip', label: 'PIP' },
            ]}
          />
          {mirrorKind === 'apt' && !mirrors.data.supported && (
            <Alert
              type="info"
              message={translate(
                'ui.this_system_does_not_support_a_single_key',
              )}
            />
          )}
          <Space wrap>
            <Select
              placeholder={translate('ui.select_mirror_source')}
              style={{ width: LAYOUT.cronTypeWidth }}
              value={selectedMirror}
              options={[
                ...(!currentMirror && mirrorAddresses?.length
                  ? [
                      {
                        value: 'current',
                        label:
                          mirrorAddresses.length === 1
                            ? translate('ui.current_4', mirrorAddresses[0])
                            : translate(
                                'ui.current_a_mirror_source',
                                mirrorAddresses.length,
                              ),
                        title: mirrorAddresses.join('、'),
                        disabled: true,
                      },
                    ]
                  : []),
                ...mirrors.data.providers.map((p) => ({
                  value: p.id,
                  label:
                    p.id === currentMirror
                      ? translate('ui.current', p.name)
                      : p.name,
                  disabled:
                    (mirrorKind === 'apt' && !mirrors.data?.supported) ||
                    p.id === currentMirror,
                })),
              ]}
              onChange={(id) =>
                confirm(
                  t('ui.switch_package_mirror'),
                  t('ui.ezpanel_backs_up_the_settings_before_applying_the'),
                  () =>
                    save('mirrors', {
                      kind: mirrorKind,
                      provider: id,
                    }),
                )
              }
            />
            <Button
              loading={busy}
              disabled={mirrorKind === 'apt' && !mirrors.data.supported}
              onClick={async () => {
                setBusy(true);
                try {
                  const r = await testMirrors(mirrorKind);
                  setMirrorRows(r.list);
                  setMirrorNotice(r.notice);
                } finally {
                  setBusy(false);
                }
              }}
            >
              {translate('ui.speeding_and_recommending')}
            </Button>
            <Button onClick={() => void mirrors.refetch()}>
              {translate('ui.refresh_2')}
            </Button>
          </Space>
          {mirrorRows && (
            <ContentSizedTable<MirrorResult>
              fillColumn={translate('ui.mirror_source')}
              size="small"
              rowKey="id"
              pagination={false}
              dataSource={[...mirrorRows].sort(
                (a, b) =>
                  Number(b.complete) - Number(a.complete) ||
                  Number(b.reachable) - Number(a.reachable) ||
                  (b.speed ?? 0) - (a.speed ?? 0),
              )}
              columns={[
                {
                  title: translate('ui.mirror_source'),
                  render: (_, r) => (
                    <>
                      <div>{r.name}</div>
                      <Typography.Text type="secondary">
                        {r.url}
                      </Typography.Text>
                    </>
                  ),
                },
                {
                  title: translate('ui.delay'),
                  render: (_, r) =>
                    r.latency === null ? '—' : `${r.latency.toFixed(1)} ms`,
                },
                {
                  title: translate('ui.download_speed'),
                  render: (_, r) =>
                    r.speed === null ? '—' : `${formatSize(r.speed)}/s`,
                },
                {
                  title: translate('ui.connect_status'),
                  render: (_, r) =>
                    r.reachable
                      ? translate('ui.reachable')
                      : translate('ui.failed'),
                },
                {
                  title: translate('ui.index_check'),
                  render: (_, r) =>
                    r.complete
                      ? translate('ui.readable')
                      : translate('ui.failed_2'),
                },
                {
                  title: translate('ui.actions_2'),
                  render: (_, r) => (
                    <Button
                      type="link"
                      disabled={!r.complete}
                      onClick={() =>
                        confirm(t('ui.use_this_mirror'), r.url, () =>
                          save('mirrors', {
                            kind: mirrorKind,
                            provider: r.id,
                          }),
                        )
                      }
                    >
                      {translate('ui.select_2')}
                    </Button>
                  ),
                },
              ]}
            />
          )}
          {mirrorNotice && <Alert type="info" message={mirrorNotice} />}
          {mirrorKind === 'apt' ? (
            mirrors.data.files.map((f) => (
              <div key={f.path}>
                <Typography.Text code>{f.path}</Typography.Text>
                <Typography.Paragraph>
                  <pre style={{ whiteSpace: 'pre-wrap' }}>{f.content}</pre>
                </Typography.Paragraph>
              </div>
            ))
          ) : (
            <Typography.Paragraph>
              <pre style={{ overflowX: 'auto' }}>
                {mirrors.data.pip || translate('ui.use_pip_default_source')}
              </pre>
            </Typography.Paragraph>
          )}
        </>
      )}
    </>
  );
}
