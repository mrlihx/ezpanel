import { t as translate } from '../../i18n';
import { useState } from 'react';
import { Button, Input, Flex, Space, Tag, Typography } from 'antd';
import { Activity } from 'lucide-react';
import { SPACING } from '../../styles/tokens';
import ContentSizedTable from '../../components/ContentSizedTable';
import SiteDiagnoseModal from './SiteDiagnoseModal';

import type { SiteSettingsState } from './SiteSettingsContent';

export default function SiteDomainsPanel({
  manageable,
  modal,
  newDomains,
  pending,
  runtime,
  save,
  setNewDomains,
  site,
}: Pick<
  SiteSettingsState,
  | 'manageable'
  | 'modal'
  | 'newDomains'
  | 'pending'
  | 'runtime'
  | 'save'
  | 'setNewDomains'
> & {
  site: NonNullable<SiteSettingsState['site']['data']>;
}) {
  const [diagnosing, setDiagnosing] = useState(false);
  const coveredSet = new Set(
    (site.sslBindings ?? []).flatMap((b) =>
      b.coveredDomains.map((d) => d.toLowerCase()),
    ),
  );
  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Flex gap={SPACING.lg} align="center" wrap>
        <Input.TextArea
          aria-label={translate('ui.add_domain_tie')}
          value={newDomains}
          onChange={(event) => setNewDomains(event.target.value)}
          autoSize={{ minRows: 5, maxRows: 8 }}
          style={{ flex: '1 1 320px' }}
          placeholder={translate('ui.one_domain_name_per_row_default_80_port')}
        />
        <Button
          type="primary"
          loading={pending}
          disabled={!manageable || !newDomains.trim()}
          onClick={async () => {
            const added = newDomains
              .split(/\r?\n/)
              .map((value) => value.trim())
              .filter(Boolean);
            if (
              await save({
                domains: [...site!.domains, ...added],
              })
            )
              setNewDomains('');
          }}
        >
          {translate('ui.add_2')}
        </Button>
      </Flex>
      <Flex justify="space-between" align="center" wrap gap={SPACING.sm}>
        <Typography.Text type="secondary">
          {translate('ui.https_port_443')}
        </Typography.Text>
        <Button
          icon={<Activity size={14} />}
          onClick={() => setDiagnosing(true)}
        >
          {translate('ui.site_medical_check_ups')}
        </Button>
      </Flex>
      <ContentSizedTable
        fillColumn="host"
        rowKey="binding"
        pagination={false}
        size="middle"
        dataSource={site.domains.map((binding) => {
          const end = binding.startsWith('[')
            ? binding.indexOf(']') + 1
            : binding.indexOf(':');
          return {
            binding,
            host: end > 0 ? binding.slice(0, end) : binding,
            port: end > 0 ? binding.slice(end + 1) || '80' : '80',
          };
        })}
        columns={[
          {
            title: translate('ui.domain_name_ip'),
            dataIndex: 'host',
            render: (host: string, { binding, port }) => {
              if (host.startsWith('*.')) return host;
              const isHttps =
                coveredSet.size > 0
                  ? coveredSet.has(host.toLowerCase())
                  : site?.sslEnabled;
              const protocol = isHttps ? 'https' : 'http';
              const authority = isHttps && port === '80' ? host : binding;
              return (
                <Typography.Link
                  href={`${protocol}://${authority}${site.runtimeAccessPath || ''}`}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  {host}
                </Typography.Link>
              );
            },
          },
          { title: translate('ui.port'), dataIndex: 'port', width: 90 },
          {
            title: 'HTTPS',
            width: 100,
            render: (_, { host, port }) => {
              if (port !== '80' && port !== '443') {
                return <Tag>{translate('ui.nonstandard_port')}</Tag>;
              }
              const covered =
                coveredSet.size > 0
                  ? coveredSet.has(host.toLowerCase())
                  : !!site?.sslEnabled;
              return covered ? (
                <Tag color="success">{translate('ui.enabled_2')}</Tag>
              ) : (
                <Tag>{translate('ui.http_only')}</Tag>
              );
            },
          },
          {
            title: translate('ui.actions_2'),
            width: 90,
            render: (_, row) => (
              <Button
                type="link"
                danger
                disabled={
                  !manageable ||
                  pending ||
                  (site!.domains.length === 1 && (!runtime || site!.sslEnabled))
                }
                onClick={() =>
                  modal.confirm({
                    title: translate('ui.remove_binding', row.binding),
                    onOk: async () => {
                      if (
                        !(await save({
                          domains: site!.domains.filter(
                            (value) => value !== row.binding,
                          ),
                        }))
                      )
                        throw new Error(
                          translate('ui.could_not_remove_the_binding'),
                        );
                    },
                  })
                }
              >
                {translate('ui.delete_3')}
              </Button>
            ),
          },
        ]}
      />
      {diagnosing && (
        <SiteDiagnoseModal site={site} onClose={() => setDiagnosing(false)} />
      )}
    </Space>
  );
}
