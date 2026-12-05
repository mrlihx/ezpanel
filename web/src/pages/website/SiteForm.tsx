import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Form,
  Input,
  Select,
  Space,
  type FormInstance,
} from 'antd';
import { FolderOpenOutlined, ReloadOutlined } from '@ant-design/icons';
import DirectoryPicker from '../file/DirectoryPicker';
import { useQuery } from '@tanstack/react-query';
import { charsetList, servers } from '../../api/database';
import { phpVersions, type SiteInput } from '../../api/website';
import { useAuth } from '../../stores/auth';
import { LAYOUT } from '../../styles/tokens';
import './SiteForm.css';
import RuntimeFields from './RuntimeFields';

export type SiteDatabaseInput = {
  serverId: string;
  name: string;
  charset: string;
  username: string;
  password: string;
};
export type SiteFormValues = Omit<SiteInput, 'domains' | 'proxyRoutes'> & {
  domains: string;
  proxyTarget?: string;
  databaseMode?: 'none' | 'create';
  database?: SiteDatabaseInput;
};

function firstBinding(domains: string) {
  const first =
    domains
      .split(/\r?\n/)
      .find((line) => line.trim())
      ?.trim() ?? '';
  const ipv6 = /^\[([^\]]+)\](?::(\d+))?$/.exec(first);
  const [name, port, ...rest] = first.split(':');
  const host = (ipv6?.[1] ?? (rest.length ? first : name))
    .toLowerCase()
    .replace(/^\*\./, '')
    .replace(/\.$/, '');
  return { host, port: Number(ipv6 ? ipv6[2] : rest.length ? '' : port) || 80 };
}

function randomPassword() {
  const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
  return (
    'Aa9!' +
    Array.from(
      crypto.getRandomValues(new Uint8Array(12)),
      (value) => alphabet[value % alphabet.length],
    ).join('')
  );
}

export default function SiteForm({
  form,
  onFinish,
  projectType = 'php',
}: {
  form: FormInstance<SiteFormValues>;
  onFinish: (values: SiteInput, database?: SiteDatabaseInput) => void;
  projectType?: SiteInput['projectType'];
}) {
  const siteRoot = useAuth((s) => s.user?.siteRoot) || '/www/wwwroot';
  const type = projectType === 'php' ? 'static' : 'proxy';
  const runtime =
    projectType === 'php' || projectType === 'proxy' ? undefined : projectType;
  const phpVersion = Form.useWatch('phpVersion', form) ?? '';
  const databaseMode = Form.useWatch('databaseMode', form);
  const serverId = Form.useWatch(['database', 'serverId'], form);
  const [directoryOpen, setDirectoryOpen] = useState(false);
  const php = useQuery({
    queryKey: ['website-php-versions'],
    queryFn: phpVersions,
    enabled: type === 'static',
  });
  const dbServers = useQuery({
    queryKey: ['db-servers'],
    queryFn: servers,
    enabled: databaseMode === 'create',
  });
  useEffect(() => {
    if (databaseMode === 'create' && !serverId && dbServers.data?.length) {
      form.setFieldValue(
        ['database', 'serverId'],
        (dbServers.data.find((item) => item.local) ?? dbServers.data[0]).id,
      );
    }
  }, [databaseMode, serverId, dbServers.data, form]);
  const charsets = useQuery({
    queryKey: ['db-charsets', serverId],
    queryFn: () => charsetList(serverId!),
    enabled: databaseMode === 'create' && !!serverId,
  });
  const installedPhp = php.data?.list.filter((item) => item.installed) ?? [];
  return (
    <>
      <Form
        form={form}
        layout="horizontal"
        labelCol={{ flex: LAYOUT.formLabelWidth }}
        wrapperCol={{ flex: 1, style: { minWidth: 0 } }}
        labelWrap
        className="site-form"
        colon={false}
        scrollToFirstError={{ block: 'nearest' }}
        initialValues={{
          type,
          projectType,
          runtimeLaunch: projectType === 'java' ? 'file' : undefined,
          domains: '',
          root: '',
          proxyTarget: '',
          phpVersion: '',
          remark: '',
          databaseMode: 'none',
        }}
        onFinish={(values) => {
          const {
            domains,
            proxyTarget,
            databaseMode: mode,
            database,
            ...site
          } = values;
          onFinish(
            {
              ...site,
              name: runtime ? site.name : '',
              remark: '',
              type,
              projectType,
              domains: domains
                .split(/\r?\n/)
                .map((line) => line.trim())
                .filter(Boolean),
              root: type === 'static' || runtime ? site.root : '',
              proxyRoutes:
                projectType === 'proxy'
                  ? [
                      {
                        name: t('ui.default_proxy'),
                        path: '/',
                        target: proxyTarget ?? '',
                        host: '$host',
                        enabled: true,
                      },
                    ]
                  : [],
              phpVersion: type === 'static' ? site.phpVersion : '',
            },
            type === 'static' && mode === 'create' && database
              ? { ...database, username: database.name.slice(0, 32) }
              : undefined,
          );
        }}
      >
        <Form.Item name="type" hidden>
          <Input />
        </Form.Item>
        <Form.Item name="projectType" hidden>
          <Input />
        </Form.Item>
        {runtime && (
          <Form.Item
            name="name"
            label={translate('ui.project_name')}
            rules={[
              {
                required: true,
                whitespace: true,
                message: translate('ui.please_enter_the_name_of_the_item'),
              },
            ]}
          >
            <Input maxLength={255} />
          </Form.Item>
        )}
        <Form.Item
          name="domains"
          label={translate('ui.domain_name')}
          rules={[
            {
              required: !runtime,
              whitespace: true,
              message: translate('ui.please_enter_a_domain_name_or_ip_one'),
            },
          ]}
          extra={translate('ui.each_row_supports_domain_names_ipv4_ipv6_and')}
        >
          <Input.TextArea
            autoSize={{ minRows: 4, maxRows: 8 }}
            placeholder={
              'example.com\nwww.example.com\n192.0.2.1:8080\n[2001:db8::1]:8080'
            }
            onChange={(event) => {
              const { host, port } = firstBinding(event.target.value);
              if (
                databaseMode === 'create' &&
                !form.isFieldTouched(['database', 'name'])
              ) {
                form.setFieldValue(
                  ['database', 'name'],
                  host.replace(/\./g, '_'),
                );
              }
              if (!form.isFieldTouched('root')) {
                const suffix = port === 80 ? '' : `_${port}`;
                form.setFieldValue(
                  'root',
                  host
                    ? `${siteRoot}/${host.replace(/:/g, '_').slice(0, 255 - suffix.length)}${suffix}`
                    : '',
                );
              }
            }}
          />
        </Form.Item>
        {projectType === 'proxy' ? (
          <Form.Item
            name="proxyTarget"
            label={translate('ui.proxy_targets')}
            rules={[{ required: true }]}
            extra={translate(
              'ui.http_https_address_which_contains_port_and_path',
            )}
          >
            <Input placeholder="http://127.0.0.1:3000" />
          </Form.Item>
        ) : (
          <>
            <Form.Item
              label={
                runtime
                  ? translate('ui.catalogue_of_items')
                  : translate('ui.root_directory')
              }
              required
              extra={
                runtime
                  ? translate(
                      'ui.the_directory_is_created_automatically_when_it_does',
                    )
                  : translate(
                      'ui.modifying_directories_does_not_move_copy_or_delete',
                    )
              }
            >
              <Space.Compact style={{ width: '100%' }}>
                <Form.Item
                  name="root"
                  noStyle
                  rules={[
                    {
                      required: true,
                      message: translate(
                        'ui.please_enter_a_site_root_directory',
                      ),
                    },
                  ]}
                >
                  <Input placeholder={`${siteRoot}/example.com`} />
                </Form.Item>
                <Button
                  aria-label={translate('ui.select_root_directory')}
                  icon={<FolderOpenOutlined />}
                  onClick={() => setDirectoryOpen(true)}
                />
              </Space.Compact>
            </Form.Item>
            {runtime && <RuntimeFields runtime={runtime} />}
            {!runtime && (
              <>
                <Form.Item
                  name="databaseMode"
                  label={translate('ui.databases_2')}
                >
                  <Select
                    options={[
                      { value: 'none', label: translate('ui.do_not_create') },
                      { value: 'create', label: 'MySQL' },
                    ]}
                    onChange={(value) => {
                      form.setFieldValue(
                        'database',
                        value === 'create'
                          ? {
                              name: firstBinding(
                                form.getFieldValue('domains') ?? '',
                              ).host.replace(/\./g, '_'),
                              password: randomPassword(),
                              charset: 'utf8mb4',
                            }
                          : undefined,
                      );
                    }}
                  />
                </Form.Item>
                {databaseMode === 'create' && (
                  <>
                    <Form.Item
                      name={['database', 'serverId']}
                      label={translate('ui.database_server')}
                      rules={[
                        {
                          required: true,
                          message: translate(
                            'ui.please_select_the_registered_database_server',
                          ),
                        },
                      ]}
                    >
                      <Select
                        loading={dbServers.isFetching}
                        placeholder={translate('ui.select_registered_server')}
                        options={dbServers.data?.map((server) => ({
                          value: server.id,
                          label: server.name,
                        }))}
                      />
                    </Form.Item>
                    <Form.Item
                      name={['database', 'name']}
                      label={translate('ui.database_name')}
                      rules={[
                        {
                          required: true,
                          pattern: /^[a-zA-Z0-9_]{1,64}$/,
                          message: translate(
                            'ui.enter_1_to_64_bit_letters_numbers_or_2',
                          ),
                        },
                      ]}
                      extra={translate(
                        'ui.automatically_creates_the_corresponding_account_number_up_to',
                      )}
                    >
                      <Input
                        placeholder={translate(
                          'ui.letters_numbers_or_underlined',
                        )}
                        maxLength={64}
                      />
                    </Form.Item>
                    <Form.Item
                      name={['database', 'charset']}
                      label={translate('ui.character_set')}
                      rules={[
                        {
                          required: true,
                          message: translate('ui.select_character_set'),
                        },
                      ]}
                    >
                      <Select
                        disabled={!serverId}
                        loading={charsets.isFetching}
                        options={charsets.data?.list.map((item) => ({
                          value: item.charset,
                        }))}
                      />
                    </Form.Item>
                    <Form.Item
                      name={['database', 'password']}
                      label={translate('ui.database_password')}
                      rules={[
                        {
                          required: true,
                          message: translate(
                            'ui.please_enter_your_database_password',
                          ),
                        },
                        { max: 1024 },
                      ]}
                    >
                      <Input
                        autoComplete="new-password"
                        addonAfter={
                          <Button
                            type="text"
                            size="small"
                            icon={<ReloadOutlined />}
                            aria-label={translate(
                              'ui.generate_random_database_password',
                            )}
                            onClick={() =>
                              form.setFieldValue(
                                ['database', 'password'],
                                randomPassword(),
                              )
                            }
                          />
                        }
                      />
                    </Form.Item>
                    {(dbServers.error || charsets.error) && (
                      <Form.Item label=" ">
                        <Alert
                          type="error"
                          message={translate(
                            'ui.database_options_reading_failed',
                          )}
                          action={
                            <Button
                              onClick={() => {
                                void dbServers.refetch();
                                if (serverId) void charsets.refetch();
                              }}
                            >
                              {translate('ui.retry')}
                            </Button>
                          }
                        />
                      </Form.Item>
                    )}
                  </>
                )}
              </>
            )}
            {!runtime && (
              <>
                <Form.Item
                  name="phpVersion"
                  label={translate('ui.php_version')}
                  extra={translate(
                    'ui.select_the_installed_and_running_php_pure_static',
                  )}
                >
                  <Select
                    loading={php.isFetching}
                    options={[
                      { value: '', label: translate('ui.pure_static') },
                      ...installedPhp.map((item) => ({
                        value: item.version,
                        label: `PHP ${item.version}${item.running ? '' : translate('ui.stopped_2')}`,
                        disabled: !item.running,
                      })),
                      ...(phpVersion &&
                      !installedPhp.some((item) => item.version === phpVersion)
                        ? [
                            {
                              value: phpVersion,
                              label: translate(
                                'ui.php_not_available',
                                phpVersion,
                              ),
                              disabled: true,
                            },
                          ]
                        : []),
                    ]}
                  />
                </Form.Item>
                {php.error && (
                  <Form.Item label=" ">
                    <Alert
                      type="error"
                      message={translate('ui.php_version_failed_to_read')}
                      action={
                        <Button onClick={() => void php.refetch()}>
                          {translate('ui.retry')}
                        </Button>
                      }
                    />
                  </Form.Item>
                )}
              </>
            )}
          </>
        )}
      </Form>
      {directoryOpen && (
        <DirectoryPicker
          initialPath={siteRoot}
          onClose={() => setDirectoryOpen(false)}
          onSelect={(path) => {
            form.setFields([
              { name: 'root', value: path, touched: true, errors: [] },
            ]);
            setDirectoryOpen(false);
          }}
        />
      )}
    </>
  );
}
