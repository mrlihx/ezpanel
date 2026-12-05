import { t as translate } from '../../i18n';
import { useEffect, useState, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Badge,
  Button,
  Checkbox,
  Descriptions,
  Divider,
  Empty,
  Flex,
  Form,
  Grid,
  Modal,
  Skeleton,
  Space,
  Switch,
  Tabs,
  Typography,
  Upload,
} from 'antd';
import { ExternalLink } from 'lucide-react';
import LogText from '../../components/LogText';
import {
  pluginAction,
  pluginDetail,
  pluginStatusLabel,
  savePluginPermissions,
  type Plugin,
} from '../../api/plugin';
import { request } from '../../api/client';
import { MONO_FONT, SPACING } from '../../styles/tokens';
import { saveBlob } from '../../utils/download';
import PluginAccessReview from './PluginAccessReview';
import PluginCapabilities from './PluginCapabilities';
import PluginEnvInput from './PluginEnvInput';
import '../apps/apps.css';

export default function PluginSettings({
  plugin,
  serviceActions,
  onClose,
  onChanged,
}: {
  plugin: Plugin;
  serviceActions: ReactNode;
  onClose: () => void;
  onChanged: () => Promise<void>;
}) {
  const { md } = Grid.useBreakpoint();
  const queryClient = useQueryClient();
  const [tab, setTab] = useState('service');
  const { message, modal } = App.useApp();
  const [isolationBusy, setIsolationBusy] = useState(false);
  const [togglingPermission, setTogglingPermission] = useState<string>();
  const [configBusy, setConfigBusy] = useState(false);
  const [configError, setConfigError] = useState('');
  const [configForm] = Form.useForm();
  const detail = useQuery({
    queryKey: ['plugin-detail', plugin.id, plugin.version],
    queryFn: () => pluginDetail(plugin.id),
    enabled: tab === 'config' || tab === 'capabilities',
  });
  const configDetail = detail.data;
  const setIsolation = async (isolated: boolean) => {
    setIsolationBusy(true);
    try {
      await pluginAction(plugin.id, 'ui-isolation', { isolated });
      await Promise.all([onChanged(), detail.refetch()]);
      message.success(
        isolated
          ? translate('ui.open_frontend_quarantined')
          : translate('ui.switched_to_original_embedded_mode'),
      );
    } catch (error) {
      message.error(
        error instanceof Error ? error.message : translate('ui.toggle_failed'),
      );
    } finally {
      setIsolationBusy(false);
    }
  };
  const togglePermission = async (code: string, enabled: boolean) => {
    if (!configDetail) return;
    const current = new Set(configDetail.disabledPermissions ?? []);
    if (enabled) current.delete(code);
    else current.add(code);
    setTogglingPermission(code);
    try {
      await savePluginPermissions(plugin.id, [...current]);
      await Promise.all([
        detail.refetch(),
        queryClient.invalidateQueries({
          queryKey: ['plugins', 'capabilities', plugin.id],
        }),
        queryClient.invalidateQueries({
          queryKey: ['plugins', 'site-actions'],
        }),
        queryClient.invalidateQueries({
          queryKey: ['plugins', 'resource-actions'],
        }),
        onChanged(),
      ]);
      message.success(
        enabled
          ? translate('ui.permissions_enabled', code)
          : translate('ui.disable_permissions', code),
      );
    } catch (error) {
      message.error(
        error instanceof Error
          ? error.message
          : translate('ui.permission_switch_failed'),
      );
    } finally {
      setTogglingPermission(undefined);
    }
  };
  const saveConfig = async (input: {
    values?: Record<string, string>;
    clear?: Record<string, boolean>;
  }) => {
    if (!configDetail) return;
    const values = { ...input.values };
    const fields = configDetail.manifest.env ?? [];
    for (const field of fields) {
      if (field.secret) {
        if (input.clear?.[field.key]) values[field.key] = '';
        else if (!values[field.key]) delete values[field.key];
      }
    }
    setConfigBusy(true);
    setConfigError('');
    try {
      await request(`/api/plugins/${encodeURIComponent(plugin.id)}/config`, {
        method: 'PUT',
        data: { values },
        silentError: true,
      });
      configForm.setFieldsValue({
        values: Object.fromEntries(
          fields
            .filter((field) => field.secret)
            .map((field) => [field.key, '']),
        ),
        clear: Object.fromEntries(
          fields
            .filter((field) => field.secret)
            .map((field) => [field.key, false]),
        ),
      });
      await Promise.all([onChanged(), detail.refetch()]);
      message.success(translate('ui.configure_saved'));
    } catch (error) {
      setConfigError(
        error instanceof Error ? error.message : translate('ui.save_failed'),
      );
    } finally {
      setConfigBusy(false);
    }
  };
  const exportConfig = () => {
    if (!configDetail) return;
    const values = Object.fromEntries(
      (configDetail.manifest.env ?? [])
        .filter((field) => !field.secret)
        .map((field) => [
          field.key,
          configDetail.config[field.key]?.value ?? '',
        ]),
    );
    saveBlob(
      JSON.stringify({ pluginId: configDetail.manifest.id, values }, null, 2),
      `${configDetail.manifest.id}-config.json`,
      'application/json',
    );
  };
  const importConfig = async (file: File) => {
    if (!configDetail) return false;
    try {
      if (file.size > 1 << 20)
        throw new Error(translate('ui.the_profile_is_too_large'));
      const data = JSON.parse(await file.text()) as {
        pluginId?: string;
        values?: Record<string, unknown>;
      };
      if (
        data.pluginId !== configDetail.manifest.id ||
        !data.values ||
        Array.isArray(data.values) ||
        typeof data.values !== 'object'
      ) {
        throw new Error(
          translate('ui.please_import_a_profile_for_this_plugin'),
        );
      }
      const values = Object.fromEntries(
        (configDetail.manifest.env ?? [])
          .filter(
            (field) =>
              !field.secret && typeof data.values?.[field.key] === 'string',
          )
          .map((field) => [field.key, data.values?.[field.key]]),
      );
      configForm.setFieldsValue({ values });
      void message.success(
        translate('ui.configuration_completed_confirm_and_save'),
      );
    } catch (error) {
      void message.error(
        error instanceof Error
          ? error.message
          : translate('ui.configure_import_failed'),
      );
    }
    return false;
  };

  const pending = detail.error ? (
    <Alert
      type="error"
      message={detail.error.message}
      action={
        <Button onClick={() => void detail.refetch()}>
          {translate('ui.retry')}
        </Button>
      }
    />
  ) : (
    <Skeleton active />
  );
  return (
    <Modal
      title={translate('ui.settings', plugin.name)}
      open
      centered
      width={1040}
      footer={null}
      maskClosable={false}
      onCancel={() => {
        if (!configBusy) onClose();
      }}
      styles={{
        body: {
          height: 'min(clamp(480px, 72dvh, 760px), calc(100dvh - 104px))',
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
          paddingTop: 10,
        },
      }}
    >
      <Tabs
        className="app-settings-tabs"
        tabPosition={md ? 'left' : 'top'}
        activeKey={tab}
        onChange={setTab}
        items={[
          {
            key: 'service',
            label: translate('ui.services_2'),
            children: (
              <div className="app-settings-stack">
                <div className="app-settings-section">
                  <div className="app-settings-section-title">
                    {translate('ui.basic_information')}
                  </div>
                  <Descriptions
                    size="small"
                    column={{ xs: 1, sm: 2 }}
                    items={[
                      {
                        key: 'state',
                        label: translate('ui.status_4'),
                        children: (
                          <Badge
                            status={
                              plugin.runtimeStatus === 'running'
                                ? 'success'
                                : plugin.runtimeStatus === 'failed'
                                  ? 'error'
                                  : 'default'
                            }
                            text={
                              pluginStatusLabel[plugin.runtimeStatus] ??
                              plugin.runtimeStatus
                            }
                          />
                        ),
                      },
                      {
                        key: 'version',
                        label: translate('ui.current_version'),
                        children: plugin.version,
                      },
                      {
                        key: 'id',
                        label: translate('ui.plugin_id'),
                        children: plugin.id,
                      },
                      {
                        key: 'type',
                        label: translate('ui.plugin_type'),
                        children:
                          plugin.type === 'process'
                            ? translate('ui.process_plugin')
                            : translate('ui.static_plugins'),
                      },
                      {
                        key: 'author',
                        label: translate('ui.author'),
                        children:
                          plugin.homepage &&
                          /^https?:\/\//i.test(plugin.homepage) ? (
                            <a
                              href={plugin.homepage}
                              target="_blank"
                              rel="noopener noreferrer"
                              style={{
                                display: 'inline-flex',
                                alignItems: 'center',
                                gap: 4,
                              }}
                            >
                              {plugin.author || plugin.homepage}
                              <ExternalLink size={12} strokeWidth={1.85} />
                            </a>
                          ) : (
                            plugin.author || '-'
                          ),
                      },
                    ]}
                  />
                </div>
                {plugin.runtimeError && (
                  <Alert type="info" message={plugin.runtimeError} />
                )}
                <div className="app-settings-section">
                  <div className="app-settings-section-title">
                    {translate('ui.service_control')}
                  </div>
                  {serviceActions}
                  <Divider style={{ marginBlock: 4 }} />
                  <div className="app-settings-row">
                    <div className="app-settings-row-info">
                      <span className="app-settings-row-title">
                        {translate('ui.front_end_quarantine')}
                      </span>
                      <Typography.Text type="secondary">
                        {translate(
                          'ui.by_default_separate_the_front_end_of_the',
                        )}
                      </Typography.Text>
                    </div>
                    <Switch
                      checked={plugin.uiMode !== 'legacy'}
                      loading={isolationBusy}
                      disabled={!!plugin.activeTaskId}
                      aria-label={translate('ui.front_end_quarantine')}
                      onChange={(checked) => {
                        if (checked) {
                          void setIsolation(true);
                        } else {
                          modal.confirm({
                            title: translate('ui.close_front_end_quarantine'),
                            content: translate(
                              'ui.the_front_end_of_the_post_closure_plugin',
                            ),
                            okText: translate('ui.confirm_close'),
                            okButtonProps: { danger: true },
                            onOk: () => setIsolation(false),
                          });
                        }
                      }}
                    />
                  </div>
                </div>
              </div>
            ),
          },
          {
            key: 'config',
            label: translate('ui.configuration'),
            children: (
              <div className="app-settings-stack">
                {configError && <Alert type="error" message={configError} />}
                {!configDetail ? (
                  pending
                ) : !configDetail.manifest.env?.length ? (
                  <Empty description={translate('ui.no_profile')} />
                ) : (
                  <div className="app-settings-section">
                    <div className="app-settings-section-title">
                      {translate('ui.environmental_variable_configuration')}
                    </div>
                    <Form
                      className="plugin-config-form"
                      form={configForm}
                      disabled={configBusy || !!plugin.activeTaskId}
                      layout={md ? 'horizontal' : 'vertical'}
                      labelAlign="left"
                      labelWrap
                      labelCol={md ? { flex: '0 0 180px' } : undefined}
                      wrapperCol={md ? { flex: '1 1 0' } : undefined}
                      colon={false}
                      initialValues={{
                        values: Object.fromEntries(
                          (configDetail.manifest.env ?? [])
                            .filter((v) => !v.secret)
                            .map((v) => [
                              v.key,
                              configDetail.config[v.key]?.value ?? '',
                            ]),
                        ),
                      }}
                      onFinish={saveConfig}
                    >
                      {configDetail.manifest.env.map((env) => (
                        <Form.Item
                          key={env.key}
                          label={env.label || env.key}
                          required={env.required}
                          extra={
                            env.help ||
                            (env.secret
                              ? translate(
                                  'ui.empty_to_maintain_original_values',
                                  configDetail.config[env.key]?.isSet
                                    ? translate('ui.set')
                                    : translate('ui.not_set'),
                                )
                              : undefined)
                          }
                        >
                          <Form.Item name={['values', env.key]} noStyle>
                            <PluginEnvInput field={env} />
                          </Form.Item>
                          {env.secret && (
                            <div className="plugin-config-secret-clear">
                              <Form.Item
                                name={['clear', env.key]}
                                valuePropName="checked"
                                noStyle
                              >
                                <Checkbox>
                                  {translate(
                                    'ui.a_visible_emptiness_of_this_secret',
                                  )}
                                </Checkbox>
                              </Form.Item>
                            </div>
                          )}
                        </Form.Item>
                      ))}
                      <div className="plugin-config-actions">
                        <Space wrap>
                          <Button
                            type="primary"
                            htmlType="submit"
                            loading={configBusy}
                          >
                            {translate('ui.save_configuration')}
                          </Button>
                          <Button onClick={exportConfig}>
                            {translate('ui.export_configuration')}
                          </Button>
                          <Upload
                            accept="application/json,.json"
                            showUploadList={false}
                            beforeUpload={importConfig}
                          >
                            <Button>
                              {translate('ui.import_configuration')}
                            </Button>
                          </Upload>
                        </Space>
                      </div>
                    </Form>
                  </div>
                )}
              </div>
            ),
          },
          {
            key: 'authorization',
            label: translate('ui.permissions'),
            children: <PluginCapabilities plugin={plugin} />,
          },
          {
            key: 'capabilities',
            label: translate('ui.capacity_2'),
            children: configDetail ? (
              <PluginAccessReview
                startCollapsed={false}
                manifest={configDetail.manifest}
                preview={configDetail.accessPreview}
                onTogglePermission={togglePermission}
                togglingPermission={togglingPermission}
              />
            ) : (
              pending
            ),
          },
          {
            key: 'logs',
            label: translate('ui.logs'),
            children:
              tab === 'logs' &&
              (plugin.type === 'process' ? (
                <PluginLogs plugin={plugin} />
              ) : (
                <Empty
                  description={translate('ui.no_process_log_for_this_plugin')}
                />
              )),
          },
        ]}
      />
    </Modal>
  );
}

function PluginLogs({ plugin }: { plugin: Plugin }) {
  const [content, setContent] = useState('');
  const [truncated, setTruncated] = useState(false);
  const [error, setError] = useState('');
  const [auto, setAuto] = useState(true);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    const refresh = async () => {
      if (document.hidden) {
        timer = setTimeout(() => void refresh(), 3000);
        return;
      }
      try {
        const data = await request<{ content: string; truncated: boolean }>(
          `/api/plugins/${plugin.id}/logs`,
          { signal: controller.signal, silentError: true },
        );
        if (controller.signal.aborted) return;
        setContent(data.content);
        setTruncated(data.truncated);
        setError('');
        if (auto) timer = setTimeout(() => void refresh(), 3000);
      } catch (e) {
        if (!controller.signal.aborted)
          setError(
            e instanceof Error ? e.message : translate('ui.could_not_read'),
          );
      }
    };
    void refresh();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [plugin.id, auto, attempt]);
  return (
    <div>
      <Flex gap={SPACING.lg} style={{ marginBottom: SPACING.lg }}>
        <Button onClick={() => setAttempt((n) => n + 1)}>
          {translate('ui.refresh_2')}
        </Button>
        <Checkbox checked={auto} onChange={(e) => setAuto(e.target.checked)}>
          {translate('ui.refresh_every_3_seconds')}
        </Checkbox>
      </Flex>
      {error && <Alert type="error" message={error} />}
      {truncated && (
        <Alert
          type="info"
          message={translate('ui.shows_only_the_end_of_the_log_earlier')}
        />
      )}
      {content ? (
        <LogText
          style={{
            fontFamily: MONO_FONT,
            whiteSpace: 'pre-wrap',
            overflowWrap: 'anywhere',
          }}
        >
          {content}
        </LogText>
      ) : (
        <Empty description={translate('ui.process_log_not_available')} />
      )}
    </div>
  );
}
