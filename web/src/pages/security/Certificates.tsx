import { useState } from 'react';
import {
  Alert,
  App,
  Card,
  Form,
  InputNumber,
  Modal,
  Select,
  Skeleton,
  Tabs,
  Typography,
} from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import CertificateWorkspace from '../../components/CertificateWorkspace';
import CertificateBrands from './CertificateBrands';
import { alertChannels, alertRules, saveAlertRule } from '../../api/alerts';
import {
  certificateDeployments,
  saveSSLBinding,
  type CertificateDeployment,
} from '../../api/website';
import { useParams } from 'react-router-dom';
import { useRoutedTab } from '../../hooks/useRoutedTab';
import RouteNotFound from '../../router/RouteNotFound';
import { LAYOUT } from '../../styles/tokens';
import { t } from '../../i18n';
import { useAuth } from '../../stores/auth';

type ReminderValues = { days: number; channelIds: string[] };
export default function Certificates() {
  const { message } = App.useApp();
  const client = useQueryClient();
  const user = useAuth((state) => state.user);
  const canManage = (module: string) =>
    user?.role === 'admin' ||
    user?.permissions
      ?.split(',')
      .some((permission) => permission === '*' || permission === module);
  const [targets, setTargets] = useState<string[]>([]);
  const [deployID, setDeployID] = useState<string>();
  const [keyword, setKeyword] = useState('');
  const [deployment, setDeployment] = useState<CertificateDeployment>();
  const { view } = useParams();
  const route = useRoutedTab(
    'securityCertificates',
    '/security/certificates',
    view,
    ['folder', 'request', 'brands'],
  );
  const [reminderForm] = Form.useForm<ReminderValues>();
  const channels = useQuery({
    queryKey: ['settings-alerts', 'channels'],
    queryFn: alertChannels,
    enabled: targets.length > 0,
  });
  const currentRule = useQuery({
    queryKey: [
      'settings-alerts',
      'rules',
      'certificate',
      `folder:${targets[0]}`,
    ],
    queryFn: ({ signal }) =>
      alertRules(
        { kind: 'certificate', target: `folder:${targets[0]}` },
        signal,
      ),
    enabled: targets.length === 1,
  });
  const reminder = useMutation({
    mutationFn: async (values: ReminderValues) => {
      const failed: string[] = [];
      const errors = new Set<string>();
      for (const id of targets) {
        const target = `folder:${id}`;
        try {
          const { list } = await alertRules({ kind: 'certificate', target });
          const rule = list.find((item) => item.enabled) ?? list[0];
          await saveAlertRule(rule?.id, {
            kind: 'certificate',
            target,
            title: rule?.title ?? t('ui.ssl_certificate_expire'),
            enabled: true,
            days: values.days,
            channelIds: values.channelIds,
            intervalSeconds: rule?.intervalSeconds ?? 3600,
            maxDaily: rule?.maxDaily ?? 1,
          });
        } catch (error) {
          failed.push(id);
          errors.add(
            error instanceof Error
              ? error.message
              : t('ui.failed_to_save_the_reminder'),
          );
        }
      }
      return { failed, errors };
    },
    onSuccess: ({ failed, errors }) => {
      setTargets(failed);
      void client.invalidateQueries({ queryKey: ['settings-alerts', 'rules'] });
      if (errors.size) void message.error([...errors].join(' · '));
      else void message.success(t('ui.batch_operation_completed'));
    },
  });
  const deployments = useQuery({
    queryKey: ['certificate-deployments', deployID, keyword],
    queryFn: ({ signal }) => certificateDeployments(deployID!, keyword, signal),
    enabled: !!deployID,
  });
  const matching = deployments.data?.list ?? [];
  const selected =
    deployment ?? (matching.length === 1 && !keyword ? matching[0] : undefined);
  const options = matching.map((target) => ({
    target,
    value: target.siteId + ':' + target.bindingId,
    label:
      target.domains.join('、') + (target.issuer ? ' – ' + target.issuer : ''),
  }));
  const deploy = useMutation({
    mutationFn: (target: CertificateDeployment) =>
      saveSSLBinding(target.siteId, {
        bindingId: target.bindingId || undefined,
        certificateId: deployID,
        domains: target.domains,
        preserveForceHttps: true,
      }),
    onSuccess: () => {
      setDeployID(undefined);
      void message.success(t('ui.certificate_deployed'));
      void client.invalidateQueries({ queryKey: ['certificates'] });
      void client.invalidateQueries({ queryKey: ['websites'] });
      void client.invalidateQueries({ queryKey: ['certificate-deployments'] });
    },
    onError: (error) => void message.error(error.message),
  });

  if (route.invalid) return <RouteNotFound back="/security/certificates" />;
  if (route.loading) return <Skeleton active />;

  return (
    <Card>
      <Tabs
        activeKey={route.tab}
        onChange={route.selectTab}
        items={[
          {
            key: 'folder',
            label: t('ui.certificate_folder'),
            children: (
              <CertificateWorkspace
                mode="folder"
                manage={{
                  onReminder: canManage('alerts') ? setTargets : undefined,
                }}
                onDeploy={
                  canManage('website')
                    ? async (id) => {
                        setKeyword('');
                        setDeployment(undefined);
                        setDeployID(id);
                        return false;
                      }
                    : undefined
                }
              />
            ),
          },
          {
            key: 'request',
            label: t('ui.request_certificate'),
            children: <CertificateWorkspace mode="free" />,
          },
          {
            key: 'brands',
            label: '证书品牌',
            children: <CertificateBrands />,
          },
        ]}
      />
      <Modal
        title={t(
          targets.length === 1
            ? 'ui.certificate_expiry_alert_action'
            : 'ui.certificate_batch_alert',
        )}
        open={targets.length > 0}
        onCancel={() => {
          if (!reminder.isPending) setTargets([]);
        }}
        onOk={() => reminderForm.submit()}
        confirmLoading={reminder.isPending}
        okText={t('ui.save_and_enable')}
        okButtonProps={{
          disabled:
            !channels.data || (targets.length === 1 && !currentRule.data),
        }}
        destroyOnHidden
      >
        {(targets.length !== 1 || currentRule.data) && (
          <Form
            key={targets.join(',')}
            form={reminderForm}
            preserve={false}
            layout="horizontal"
            labelCol={{ flex: LAYOUT.formLabelWidth }}
            wrapperCol={{ flex: 1 }}
            labelWrap
            colon={false}
            initialValues={{
              days:
                targets.length === 1
                  ? (currentRule.data?.list[0]?.days ?? 30)
                  : 30,
              channelIds:
                targets.length === 1
                  ? (currentRule.data?.list[0]?.channelIds ?? [])
                  : [],
            }}
            onFinish={(values) => reminder.mutate(values)}
          >
            <Form.Item
              name="days"
              label={t('ui.days_in_advance')}
              rules={[{ required: true }]}
            >
              <InputNumber min={1} max={365} precision={0} />
            </Form.Item>
            <Form.Item
              name="channelIds"
              label={t('ui.channel_of_notification')}
              rules={[{ required: true, type: 'array', min: 1 }]}
            >
              <Select
                mode="multiple"
                loading={channels.isFetching}
                options={channels.data?.list
                  .filter((item) => item.enabled)
                  .map((item) => ({ value: item.id, label: item.name }))}
              />
            </Form.Item>
          </Form>
        )}
        {(channels.error ||
          (targets.length === 1 ? currentRule.error : null)) && (
          <Alert
            type="error"
            message={channels.error?.message ?? currentRule.error?.message}
          />
        )}
      </Modal>
      <Modal
        open={!!deployID}
        title={t('ui.deploy_certificate')}
        width={LAYOUT.databaseModalWidth}
        confirmLoading={deploy.isPending}
        onCancel={() => {
          if (!deploy.isPending) setDeployID(undefined);
        }}
        onOk={() => selected && deploy.mutate(selected)}
        okButtonProps={{ disabled: !selected }}
      >
        <Form
          layout="horizontal"
          labelCol={{ flex: LAYOUT.formLabelWidth }}
          wrapperCol={{ flex: 1 }}
          labelWrap
          colon={false}
        >
          <Form.Item label={t('ui.certificate_deployed_sites')} required>
            <Select
              aria-label={t('ui.certificate_deployed_sites')}
              showSearch
              filterOption={false}
              onSearch={setKeyword}
              loading={deployments.isFetching}
              value={
                selected && {
                  value: selected.siteId + ':' + selected.bindingId,
                  label:
                    selected.domains.join('、') +
                    (selected.issuer ? ' – ' + selected.issuer : ''),
                }
              }
              labelInValue
              options={options}
              placeholder={t('ui.select_a_site_to_verify')}
              notFoundContent={t('ui.certificate_no_matching_sites')}
              onChange={(_, option) => {
                if (option && !Array.isArray(option))
                  setDeployment(option.target);
              }}
              optionRender={({ data }) => {
                const { target, label } = data;
                const expiry = target.expireAt
                  ? new Date(target.expireAt)
                  : undefined;
                const validDate = expiry && expiry.getFullYear() > 1;
                const days = validDate
                  ? Math.ceil(
                      (expiry.getTime() - deployments.dataUpdatedAt) / 86400000,
                    )
                  : 0;
                return (
                  <div>
                    <Typography.Text strong>{label}</Typography.Text>
                    <br />
                    <Typography.Text type="secondary">
                      {target.siteName} ·{' '}
                      {validDate
                        ? t(
                            'ui.certificate_deployment_expiry',
                            target.expireAt?.slice(0, 10),
                            days > 0
                              ? t('ui.certificate_days_left', days)
                              : t('ui.expired_2'),
                          )
                        : t('ui.unconfigured_certificate')}
                    </Typography.Text>
                  </div>
                );
              }}
            />
          </Form.Item>
        </Form>
        {deployments.error && (
          <Alert type="error" message={deployments.error.message} />
        )}
      </Modal>
    </Card>
  );
}
