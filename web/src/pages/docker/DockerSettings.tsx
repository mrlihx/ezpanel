import { t as translate } from '../../i18n';
import { lazy, Suspense, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Form,
  Input,
  Dropdown,
  Skeleton,
  Space,
  Tabs,
} from 'antd';
import { useMutation, useQuery } from '@tanstack/react-query';
import { request } from '../../api/client';
import {
  applicationSettings,
  saveApplicationSettings,
} from '../../api/software';
import { useIsAdmin } from '../../stores/auth';

const CodeEditor = lazy(() => import('../../components/CodeEditor'));

type BasicConfig = { mirrors: string; insecureRegistries: string };
type Draft = { revision: string } & (BasicConfig | { content: string });

function readBasicConfig(content: string): BasicConfig | undefined {
  try {
    const document = JSON.parse(content);
    if (!document || typeof document !== 'object' || Array.isArray(document))
      return;
    return {
      mirrors: (document['registry-mirrors'] ?? []).join('\n'),
      insecureRegistries: (document['insecure-registries'] ?? []).join('\n'),
    };
  } catch {
    return;
  }
}

function addresses(text: string) {
  return [
    ...new Set(
      text
        .split('\n')
        .map((line) => line.trim())
        .filter(Boolean),
    ),
  ];
}

export default function DockerSettings({
  installed,
  busy,
  run,
  tab,
  setTab,
}: {
  installed: boolean;
  tab: string;
  setTab: (next: string) => void;
  busy: boolean;
  run: (job: () => Promise<unknown>) => Promise<void>;
}) {
  const { message, modal } = App.useApp();
  const canEdit = useIsAdmin();
  const [draft, setDraft] = useState<Draft>();
  const config = useQuery({
    queryKey: ['app-settings', 'docker'],
    queryFn: () => applicationSettings('docker'),
    enabled: installed,
  });
  const save = useMutation({
    mutationFn: (next: Draft) =>
      run(async () => {
        if ('content' in next) {
          await saveApplicationSettings('docker', next.content, next.revision);
        } else {
          await request('/api/software/docker/settings', {
            method: 'PATCH',
            data: {
              revision: next.revision,
              mirrors: addresses(next.mirrors),
              insecureRegistries: addresses(next.insecureRegistries),
            },
          });
        }
        await config.refetch();
        setDraft(undefined);
        message.success(
          'content' in next
            ? translate(
                'ui.configure_saved_some_options_need_to_restart_docker',
              )
            : translate(
                'ui.configuration_saved_effective_after_reloading_docker_configuration',
              ),
        );
      }),
  });

  if (!installed) return null;
  if (config.isPending) return <Skeleton active />;
  if (!config.data)
    return (
      <Alert
        type="error"
        message={config.error?.message}
        action={
          <Button onClick={() => void config.refetch()}>
            {translate('ui.retry')}
          </Button>
        }
      />
    );

  const { content, revision } = config.data;
  const basic = draft && 'mirrors' in draft ? draft : readBasicConfig(content);
  const currentMirrors = addresses(basic?.mirrors ?? '');
  const mirrorOptions = (config.data.mirrorCandidates ?? [])
    .filter((mirror) => !currentMirrors.includes(mirror))
    .map((mirror) => ({ key: mirror, label: mirror }));
  const disabled = busy || save.isPending;
  const changeTab = (next: string) => {
    if (disabled) return;
    if (draft) {
      modal.confirm({
        title: translate('ui.abandon_current_unsaved_changes'),
        okText: translate('ui.discard_changes'),
        cancelText: translate('ui.continue_editing'),
        onOk: () => {
          setDraft(undefined);
          setTab(next);
        },
      });
    } else setTab(next);
  };

  return (
    <>
      <Tabs
        type="card"
        size="small"
        activeKey={tab}
        onChange={changeTab}
        items={[
          {
            key: 'basic',
            label: translate('ui.basic_configuration'),
            children: basic ? (
              <Form
                layout="vertical"
                style={{ maxWidth: 560 }}
                disabled={disabled || !canEdit}
              >
                <Form.Item
                  label={translate('ui.mirror_acceleration_address')}
                  htmlFor="docker-mirrors"
                  extra={translate(
                    'ui.one_http_or_https_address_per_line_leave',
                  )}
                >
                  <Input.TextArea
                    id="docker-mirrors"
                    placeholder="https://mirror.example.com"
                    autoSize={{ minRows: 3, maxRows: 8 }}
                    value={basic.mirrors}
                    onChange={(event) =>
                      setDraft({
                        ...basic,
                        revision: draft?.revision ?? revision,
                        mirrors: event.target.value,
                      })
                    }
                  />
                </Form.Item>
                {mirrorOptions.length > 0 && (
                  <Form.Item>
                    <Dropdown
                      disabled={disabled || !canEdit}
                      trigger={['click']}
                      menu={{
                        items: mirrorOptions,
                        onClick: ({ key }) =>
                          setDraft({
                            ...basic,
                            revision: draft?.revision ?? revision,
                            mirrors: [...currentMirrors, key].join('\n'),
                          }),
                      }}
                    >
                      <Button>
                        {translate('ui.add_recommended_mirror_source')}
                      </Button>
                    </Dropdown>
                  </Form.Item>
                )}
                <Form.Item
                  label={translate('ui.address_of_private_warehouse')}
                  htmlFor="docker-insecure-registries"
                  extra={translate(
                    'ui.the_warehouse_account_number_can_be_set_in',
                  )}
                >
                  <Input.TextArea
                    id="docker-insecure-registries"
                    placeholder="registry.example.com:5000"
                    autoSize={{ minRows: 3, maxRows: 8 }}
                    value={basic.insecureRegistries}
                    onChange={(event) =>
                      setDraft({
                        ...basic,
                        revision: draft?.revision ?? revision,
                        insecureRegistries: event.target.value,
                      })
                    }
                  />
                </Form.Item>
              </Form>
            ) : (
              <Alert
                type="warning"
                message={translate(
                  'ui.configure_cannot_be_read_fix_daemon_json_in',
                )}
              />
            ),
          },
          {
            key: 'full',
            label: translate('ui.configure_all'),
            children: (
              <div
                style={{ height: 400, background: '#1e1e1e', marginBottom: 16 }}
              >
                <Suspense fallback={<Skeleton active />}>
                  <CodeEditor
                    path="daemon.json"
                    editorTheme="vs-dark"
                    value={
                      draft && 'content' in draft ? draft.content : content
                    }
                    readOnly={disabled || !canEdit}
                    onChange={(content) =>
                      setDraft({
                        revision: draft?.revision ?? revision,
                        content,
                      })
                    }
                  />
                </Suspense>
              </div>
            ),
          },
        ]}
      />
      <Space wrap>
        <Button
          type="primary"
          disabled={!draft || disabled || !canEdit}
          loading={save.isPending}
          onClick={() => draft && save.mutate(draft)}
        >
          {translate('ui.save_configuration')}
        </Button>
        <Button
          disabled={disabled}
          loading={config.isFetching}
          onClick={() => {
            setDraft(undefined);
            void config.refetch();
          }}
        >
          {translate('ui.reload')}
        </Button>
      </Space>
      {config.isError && (
        <Alert
          type="error"
          message={config.error.message}
          style={{ marginTop: 12 }}
        />
      )}
    </>
  );
}
