import { t as translate } from '../../i18n';
import { Button, Select, Spin, Typography } from 'antd';
import { lazy, Suspense, useState } from 'react';
import { saveRewrite } from '../../api/website';

import type { SiteSettingsState } from './SiteSettingsContent';
const CodeEditor = lazy(() => import('../../components/CodeEditor'));

const phpFrontController =
  'location / {\n    try_files $uri $uri/ /index.php$is_args$args;\n}';

const presets = [
  {
    label: 'WordPress',
    rule: 'location / {\n    try_files $uri $uri/ /index.php?$args;\n}',
  },
  {
    label: 'Laravel',
    rule: 'location / {\n    try_files $uri $uri/ /index.php?$query_string;\n}',
  },
  {
    label: 'ThinkPHP',
    rule: 'location / {\n    if (!-e $request_filename) {\n        rewrite ^(.*)$ /index.php?s=$1 last;\n    }\n}',
  },
  {
    label: 'Symfony',
    rule: 'location / {\n    try_files $uri /index.php$is_args$args;\n}',
  },
  { label: 'Yii 2', rule: phpFrontController },
  { label: 'CodeIgniter 4', rule: phpFrontController },
];

export default function SiteRewritePanel({
  apply,
  canRewrite,
  id,
  manageable,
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
  | 'pending'
  | 'rewrite'
  | 'runtime'
  | 'setRewrite'
> & {
  site: NonNullable<SiteSettingsState['site']['data']>;
}) {
  const [selectedPreset, setSelectedPreset] = useState<string | undefined>(
    'current',
  );
  return (
    <div className="website-settings-fill-panel">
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
          value={selectedPreset}
          style={{ width: 240, maxWidth: '100%' }}
          disabled={!manageable || !canRewrite}
          onChange={(value: string) => {
            setSelectedPreset(value);
            setRewrite(
              value === 'current'
                ? site.rewriteRule
                : presets.find(({ label }) => label === value)!.rule,
            );
          }}
          options={[
            { value: 'current', label: translate('ui.current_2') },
            ...presets.map(({ label }) => ({ value: label, label })),
          ]}
        />
      )}
      <div className="website-log-box-fill">
        <Suspense fallback={<Spin />}>
          <CodeEditor
            path={`rewrite-${id}.conf`}
            language="nginx"
            value={rewrite ?? site.rewriteRule}
            onChange={(value) => {
              setSelectedPreset(undefined);
              setRewrite(value);
            }}
            readOnly={!manageable || !canRewrite}
          />
        </Suspense>
      </div>
      <Button
        type="primary"
        style={{ alignSelf: 'flex-start' }}
        loading={pending}
        disabled={!manageable || !canRewrite}
        onClick={() =>
          void apply(() => saveRewrite(id, rewrite ?? site!.rewriteRule))
        }
      >
        {translate('ui.save_2')}
      </Button>
    </div>
  );
}
