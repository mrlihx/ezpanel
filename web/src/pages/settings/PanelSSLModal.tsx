import { t as translate } from '../../i18n';
import { useState } from 'react';
import {
  Alert,
  Button,
  Col,
  Descriptions,
  Form,
  Input,
  Modal,
  Row,
  Tabs,
} from 'antd';
import CertificateWorkspace from '../../components/CertificateWorkspace';
import type { NetworkSettings, PanelSettings } from '../../api/settings';
import { LAYOUT, MONO_FONT, SPACING } from '../../styles/tokens';
import { getActiveNodeOrigin } from '../../stores/node';
import { formatTime } from '../../utils/format';

export default function PanelSSLModal({
  settings,
  boundDomain,
  busy,
  onApply,
  onClose,
}: {
  settings: PanelSettings;
  boundDomain: string;
  busy: boolean;
  onApply: (values: NetworkSettings) => Promise<void>;
  onClose: () => void;
}) {
  const [form] = Form.useForm();
  const [tab, setTab] = useState('current');
  const info = settings.certificateInfo;
  const domain =
    boundDomain ||
    new URL(settings.publicUrl || getActiveNodeOrigin()).hostname;
  async function deploy(certificateId: string) {
    await onApply({
      boundDomain,
      sslEnabled: true,
      certificate: '',
      certificateId,
    });
  }
  return (
    <Modal
      open
      maskClosable={false}
      title={translate('ui.panel_ssl_configuration')}
      width={LAYOUT.toolboxWidth}
      onCancel={onClose}
      footer={null}
    >
      <Form
        form={form}
        component={false}
        layout="vertical"
        initialValues={{
          certificate: settings.certificate,
          privateKey: settings.privateKey ?? '',
        }}
        onFinish={(values) =>
          void onApply({
            boundDomain,
            sslEnabled: true,
            certificate: values.certificate,
            privateKey: values.privateKey,
          })
        }
      >
        <Tabs
          activeKey={tab}
          onChange={setTab}
          items={[
            {
              key: 'current',
              label: translate('ui.current_certificate'),
              forceRender: true,
              children: (
                <>
                  {info && (
                    <Descriptions
                      size="small"
                      column={{ xs: 1, sm: 2 }}
                      style={{ marginBottom: SPACING.lg }}
                      items={[
                        {
                          key: 'domains',
                          label: translate('ui.certificate_domain_name'),
                          children: info.domains.join('、'),
                          span: 2,
                        },
                        {
                          key: 'issuer',
                          label: translate('ui.issuer'),
                          children: info.issuer,
                        },
                        {
                          key: 'expiry',
                          label: translate('ui.due_date'),
                          children: formatTime(info.notAfter),
                        },
                      ]}
                    />
                  )}
                  <Row gutter={SPACING.lg}>
                    <Col xs={24} md={12}>
                      <Form.Item
                        label={translate('ui.certificate_pem')}
                        name="certificate"
                        rules={[
                          {
                            required: tab === 'current',
                            message: translate(
                              'ui.please_complete_the_certificate_chain',
                            ),
                          },
                        ]}
                        extra={translate(
                          'ui.the_complete_certificate_chain_must_have_an_extension',
                        )}
                      >
                        <Input.TextArea
                          rows={12}
                          style={{ fontFamily: MONO_FONT }}
                          placeholder="-----BEGIN CERTIFICATE-----"
                          spellCheck={false}
                        />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={12}>
                      <Form.Item
                        label={translate('ui.private_key_key')}
                        name="privateKey"
                        rules={[
                          {
                            required:
                              tab === 'current' && !settings.keyConfigured,
                            message: translate(
                              'ui.please_fill_in_the_private_key_matching_the',
                            ),
                          },
                        ]}
                        extra={
                          settings.keyConfigured
                            ? translate(
                                'ui.leave_empty_the_saved_private_key_to_continue',
                              )
                            : translate(
                                'ui.please_paste_the_pem_private_key_matching_the',
                              )
                        }
                      >
                        <Input.TextArea
                          rows={12}
                          style={{ fontFamily: MONO_FONT }}
                          placeholder="-----BEGIN PRIVATE KEY-----"
                          autoComplete="off"
                          spellCheck={false}
                        />
                      </Form.Item>
                    </Col>
                  </Row>
                </>
              ),
            },
            {
              key: 'free',
              label: translate('ui.request_certificate'),
              children: (
                <CertificateWorkspace
                  mode="free"
                  defaultDomains={[domain]}
                  autoTempSite
                  onDeploy={deploy}
                />
              ),
            },
            {
              key: 'folder',
              label: translate('ui.certificate_folder'),
              children: (
                <CertificateWorkspace mode="folder" onDeploy={deploy} />
              ),
            },
          ]}
        />
        <Alert
          type="info"
          showIcon
          message={translate('ui.when_you_save_or_deploy_the_certificate_the')}
          style={{ marginBottom: SPACING.lg }}
        />
        {tab === 'current' && (
          <Button type="primary" onClick={() => form.submit()} loading={busy}>
            {translate('ui.save_and_apply')}
          </Button>
        )}
      </Form>
    </Modal>
  );
}
