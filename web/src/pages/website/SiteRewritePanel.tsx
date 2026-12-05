import { t as translate } from '../../i18n';
import { Button, Select, Space, Spin, Typography } from 'antd';
import { lazy, Suspense } from 'react';
import { saveRewrite } from '../../api/website';

import type { SiteSettingsState } from './SiteSettingsContent';
const CodeEditor = lazy(() => import('../../components/CodeEditor'));

export default function SiteRewritePanel({
  apply,
  canRewrite,
  id,
  manageable,
  modal,
  pending,
  rewrite,
  runtime,
  setRewrite,
  site,
}: Pick<
  SiteSettingsState,
  | 'apply'
  | 'canRewrite'
  | 'id'
  | 'manageable'
  | 'modal'
  | 'pending'
  | 'rewrite'
  | 'runtime'
  | 'setRewrite'
> & {
  site: NonNullable<SiteSettingsState['site']['data']>;
}) {
  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      <Typography.Text type="secondary">
        {runtime
          ? translate('ui.fills_out_the_rules_in_the_proxy_to')
          : translate(
              'ui.supports_complete_nginx_pseudo_static_rules_which_contain',
            )}
      </Typography.Text>
      {site.type === 'static' && !site.rewriteRule && (
        <Typography.Text type="secondary">
          {translate(
            site.legacyPhpFallback && site.phpVersion
              ? 'ui.website_legacy_php_fallback'
              : 'ui.website_missing_paths_return_404',
          )}
        </Typography.Text>
      )}
      {site.type === 'static' && (
        <Select
          aria-label={translate('ui.false_static_template')}
          placeholder={translate('ui.select_common_rules')}
          value={null}
          style={{ width: 240 }}
          disabled={site.type !== 'static'}
          onChange={(value: string | null) => {
            if (!value) return;
            const presets: Record<string, string> = {
              wordpress: 'try_files $uri $uri/ /index.php?$args;',
              laravel: 'try_files $uri $uri/ /index.php?$query_string;',
              thinkphp:
                'if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php?s=$1 last;\n}',
              spa: 'try_files $uri $uri/ /index.html;',
              clear: '',
            };
            modal.confirm({
              title: translate('ui.replace_the_current_pseudostatic_rule'),
              content: translate(
                'ui.the_selected_template_replaces_the_contents_of_the',
              ),
              onOk: () => setRewrite(presets[value]),
            });
          }}
          options={[
            { value: 'wordpress', label: 'WordPress' },
            { value: 'laravel', label: 'Laravel' },
            { value: 'thinkphp', label: 'ThinkPHP' },
            {
              value: 'spa',
              label: translate('ui.single_page_application_spa'),
            },
            { value: 'clear', label: translate('ui.clear_rules') },
          ]}
        />
      )}
      <div style={{ height: 350 }}>
        <Suspense fallback={<Spin />}>
          <CodeEditor
            path={`rewrite-${id}.conf`}
            language="nginx"
            value={rewrite ?? site.rewriteRule}
            onChange={setRewrite}
            readOnly={!manageable || !canRewrite}
          />
        </Suspense>
      </div>
      <Button
        type="primary"
        loading={pending}
        disabled={!manageable || !canRewrite}
        onClick={() =>
          void apply(() => saveRewrite(id, rewrite ?? site!.rewriteRule))
        }
      >
        {translate('ui.save_2')}
      </Button>
    </Space>
  );
}
