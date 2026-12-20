import { bi, t as translate } from '../../i18n';
import { useEffect, useState } from 'react';
import SiteDirectoryFields from './SiteDirectoryFields';
import {
  Alert,
  App,
  AutoComplete,
  Button,
  Form,
  Space,
  Switch,
  Typography,
} from 'antd';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  fixWebsitePermissions,
  saveSiteRunDirectory,
  siteExtras,
  siteSubdirs,
} from '../../api/website';
import { SPACING } from '../../styles/tokens';

import type { SiteSettingsState } from './SiteSettingsContent';

export default function SiteDirectoryPanel({
  manageable,
  pending,
  runtime,
  save,
  site,
}: Pick<SiteSettingsState, 'manageable' | 'pending' | 'runtime' | 'save'> & {
  site: NonNullable<SiteSettingsState['site']['data']>;
}) {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [form] = Form.useForm();
  const [fixing, setFixing] = useState(false);
  const [savingRunDir, setSavingRunDir] = useState(false);
  const [runDirError, setRunDirError] = useState('');
  const showRoot = site.type === 'static' || !!runtime;
  const showRunDir = site.type === 'static' && !runtime;

  const extrasQuery = useQuery({
    queryKey: ['website-extras', site.id],
    queryFn: () => siteExtras(site.id),
    enabled: showRunDir,
  });
  const subdirsQuery = useQuery({
    queryKey: ['website-subdirs', site.id, site.root],
    queryFn: () => siteSubdirs(site.id),
    enabled: showRunDir && Boolean(site.root),
  });

  useEffect(() => {
    form.setFieldsValue({
      root: site.root,
      name: site.name,
      remark: site.remark,
    });
  }, [form, site.root, site.name, site.remark]);

  useEffect(() => {
    if (!showRunDir || !extrasQuery.data) return;
    form.setFieldsValue({
      runDirectory: extrasQuery.data.runDirectory || '/',
      openBasedirEnabled: extrasQuery.data.openBasedirEnabled ?? true,
    });
  }, [form, showRunDir, extrasQuery.data]);

  const handleFinish = async (values: {
    name: string;
    remark?: string;
    root?: string;
    runDirectory?: string;
    openBasedirEnabled?: boolean;
  }) => {
    setRunDirError('');
    const { runDirectory, openBasedirEnabled, ...siteValues } = values;
    const baseChanged =
      (siteValues.name ?? '') !== (site.name ?? '') ||
      (siteValues.remark ?? '') !== (site.remark ?? '') ||
      (showRoot && (siteValues.root ?? '') !== (site.root ?? ''));
    const normalized = (runDirectory ?? '/').trim() || '/';
    const current = extrasQuery.data?.runDirectory || '/';
    const nextOpenBasedir = openBasedirEnabled ?? true;
    const currentOpenBasedir = extrasQuery.data?.openBasedirEnabled ?? true;
    const runDirChanged =
      showRunDir &&
      (normalized !== current || nextOpenBasedir !== currentOpenBasedir);

    if (baseChanged || !runDirChanged) {
      const saved = await save(siteValues);
      if (!saved) return;
    }
    if (runDirChanged) {
      setSavingRunDir(true);
      try {
        await saveSiteRunDirectory(site.id, normalized, nextOpenBasedir);
        void queryClient.invalidateQueries({
          queryKey: ['website-extras', site.id],
        });
        void queryClient.invalidateQueries({
          queryKey: ['website-config', site.id],
        });
        void message.success(
          bi(
            '目录与防跨站设置已保存并生效',
            'Directory and anti-XSS settings saved and applied',
          ),
        );
      } catch (e) {
        setRunDirError(
          e instanceof Error ? e.message : translate('ui.save_failed'),
        );
      } finally {
        setSavingRunDir(false);
      }
    }
  };

  const subdirOptions = (subdirsQuery.data ?? ['/']).map((dir) => ({
    value: dir,
    label: dir,
  }));

  return (
    <Form
      form={form}
      layout="horizontal"
      labelCol={{ flex: '140px' }}
      wrapperCol={{ flex: '1 1 0', style: { minWidth: 0 } }}
      colon={false}
      initialValues={{
        root: site.root,
        name: site.name,
        remark: site.remark,
        runDirectory: extrasQuery.data?.runDirectory || '/',
        openBasedirEnabled: extrasQuery.data?.openBasedirEnabled ?? true,
      }}
      onFinish={(values) => void handleFinish(values)}
    >
      {runDirError && (
        <Alert
          type="error"
          showIcon
          message={runDirError}
          style={{ marginBottom: SPACING.md }}
        />
      )}
      <SiteDirectoryFields showRoot={showRoot} />
      {showRunDir && (
        <>
          <Form.Item
            name="runDirectory"
            label={bi('运行目录', 'Run Directory')}
            extra={
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {bi(
                  '部分程序需要指定二级目录作为运行目录，如 ThinkPHP / Laravel 请选择 /public（不影响 PHP open_basedir 与站点备份范围）',
                  'Some frameworks require a subdirectory as the public root, e.g. /public for ThinkPHP / Laravel (does not affect open_basedir or backup scope)',
                )}
              </Typography.Text>
            }
          >
            <AutoComplete
              options={subdirOptions}
              placeholder="/"
              style={{ maxWidth: 320 }}
              filterOption={(inputValue, option) =>
                (option?.value ?? '')
                  .toLowerCase()
                  .includes(inputValue.trim().toLowerCase())
              }
            />
          </Form.Item>
          {site.phpVersion && (
            <Form.Item
              name="openBasedirEnabled"
              label={bi('防跨站攻击', 'Anti-XSS (open_basedir)')}
              valuePropName="checked"
              extra={
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {bi(
                    '限制 PHP 仅能访问当前网站根目录（open_basedir），防止跨目录读取其他站点文件；仅在需要跨目录共享代码或软链接时建议关闭',
                    'Restricts PHP to this site root via open_basedir to prevent cross-site file access; disable only if shared symlinks are required',
                  )}
                </Typography.Text>
              }
            >
              <Switch />
            </Form.Item>
          )}
        </>
      )}
      <Form.Item label=" ">
        <Space wrap>
          <Button
            type="primary"
            htmlType="submit"
            loading={pending || savingRunDir}
            disabled={!manageable}
          >
            {translate('ui.save_2')}
          </Button>
          {showRoot && site.root && (
            <Button
              loading={fixing}
              disabled={!manageable || pending || savingRunDir}
              onClick={async () => {
                setFixing(true);
                try {
                  const res = await fixWebsitePermissions(site.id);
                  void message.success(
                    translate(
                      'ui.directory_permissions_restored_to',
                      res.owner,
                      res.mode,
                    ),
                  );
                } finally {
                  setFixing(false);
                }
              }}
            >
              {translate('ui.fix_directory_permissions')}
            </Button>
          )}
        </Space>
      </Form.Item>
    </Form>
  );
}
