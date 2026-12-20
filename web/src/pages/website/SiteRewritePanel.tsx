import { bi, t as translate } from '../../i18n';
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
    label: 'ThinkPHP (5 / 6 / 8)',
    rule: 'location / {\n    if (!-e $request_filename) {\n        rewrite ^(.*)$ /index.php?s=$1 last;\n    }\n}',
  },
  {
    label: 'Typecho',
    rule: 'location / {\n    if (!-e $request_filename) {\n        rewrite ^(.*)$ /index.php$1 last;\n    }\n}',
  },
  {
    label: 'Z-BlogPHP',
    rule: 'location / {\n    if (-f $request_filename/index.html) {\n        rewrite (.*) $1/index.html break;\n    }\n    if (-f $request_filename/index.php) {\n        rewrite (.*) $1/index.php;\n    }\n    if (!-f $request_filename) {\n        rewrite (.*) /index.php;\n    }\n}',
  },
  {
    label: 'Discuz! X',
    rule: 'location / {\n    rewrite ^([^\\.]*)/topic-(.+)\\.html$ $1/portal.php?mod=topic&topic=$2 last;\n    rewrite ^([^\\.]*)/article-([0-9]+)-([0-9]+)\\.html$ $1/portal.php?mod=view&aid=$2&page=$3 last;\n    rewrite ^([^\\.]*)/forum-(\\w+)-([0-9]+)\\.html$ $1/forum.php?mod=forumdisplay&fid=$2&page=$3 last;\n    rewrite ^([^\\.]*)/thread-([0-9]+)-([0-9]+)-([0-9]+)\\.html$ $1/forum.php?mod=viewthread&tid=$2&extra=page%3D$4&page=$3 last;\n    rewrite ^([^\\.]*)/group-([0-9]+)-([0-9]+)\\.html$ $1/forum.php?mod=group&fid=$2&page=$3 last;\n    rewrite ^([^\\.]*)/space-(username|uid)-(.+)\\.html$ $1/home.php?mod=space&$2=$3 last;\n    rewrite ^([^\\.]*)/blog-([0-9]+)-([0-9]+)\\.html$ $1/home.php?mod=space&uid=$2&do=blog&id=$3 last;\n    rewrite ^([^\\.]*)/(fid|tid)-([0-9]+)\\.html$ $1/index.php?action=$2&value=$3 last;\n    rewrite ^([^\\.]*)/([a-z]+[a-z0-9_]*)-([a-z0-9_\\-]+)\\.html$ $1/plugin.php?id=$2:$3 last;\n    if (!-e $request_filename) {\n        return 404;\n    }\n}',
  },
  {
    label: 'PbootCMS',
    rule: 'location / {\n    if (!-e $request_filename) {\n        rewrite ^/(.*)$ /index.php?p=$1 last;\n    }\n}',
  },
  {
    label: bi('DedeCMS (织梦)', 'DedeCMS'),
    rule: 'location / {\n    rewrite "^/index\\.html$" /index.php last;\n    rewrite "^/list-([0-9]+)\\.html$" /plus/list.php?tid=$1 last;\n    rewrite "^/list-([0-9]+)-([0-9]+)-([0-9]+)\\.html$" /plus/list.php?tid=$1&totalresult=$2&PageNo=$3 last;\n    rewrite "^/view-([0-9]+)-1\\.html$" /plus/view.php?arcID=$1 last;\n    rewrite "^/view-([0-9]+)-([0-9]+)\\.html$" /plus/view.php?aid=$1&pageno=$2 last;\n}',
  },
  {
    label: bi('帝国 CMS (EmpireCMS)', 'EmpireCMS'),
    rule: 'location / {\n    rewrite ^([^\\.]*)/listinfo-(.+?)-(.+?)\\.html$ $1/e/action/ListInfo/index.php?classid=$2&page=$3 last;\n    rewrite ^([^\\.]*)/showinfo-(.+?)-(.+?)-(.+?)\\.html$ $1/e/action/ShowInfo.php?classid=$2&id=$3&page=$4 last;\n    rewrite ^([^\\.]*)/infotype-(.+?)-(.+?)\\.html$ $1/e/action/InfoType/index.php?ttid=$2&page=$3 last;\n    rewrite ^([^\\.]*)/tags-(.+?)-(.+?)\\.html$ $1/e/tags/index.php?tagname=$2&page=$3 last;\n}',
  },
  {
    label: bi('易优 CMS (EyouCMS)', 'EyouCMS'),
    rule: 'location / {\n    if (!-e $request_filename) {\n        rewrite ^(.*)$ /index.php?s=$1 last;\n    }\n}',
  },
  {
    label: bi('苹果 CMS (MacCMS v10)', 'MacCMS v10'),
    rule: 'location / {\n    if (!-e $request_filename) {\n        rewrite ^/index.php(.*)$ /index.php?s=$1 last;\n        rewrite ^/api.php(.*)$ /api.php?s=$1 last;\n        rewrite ^/admin.php(.*)$ /admin.php?s=$1 last;\n        rewrite ^(.*)$ /index.php?s=$1 last;\n    }\n}',
  },
  {
    label: 'Drupal',
    rule: 'location / {\n    try_files $uri /index.php?$query_string;\n}',
  },
  {
    label: 'Joomla',
    rule: 'location / {\n    try_files $uri $uri/ /index.php?$args;\n}',
  },
  {
    label: 'Flarum',
    rule: 'location / {\n    try_files $uri $uri/ /index.php?$query_string;\n}',
  },
  {
    label: 'Symfony',
    rule: 'location / {\n    try_files $uri /index.php$is_args$args;\n}',
  },
  { label: 'Yii 2', rule: phpFrontController },
  { label: 'CodeIgniter 4', rule: phpFrontController },
  { label: 'CakePHP', rule: phpFrontController },
  {
    label: 'Phalcon',
    rule: 'location / {\n    try_files $uri $uri/ /index.php?_url=$uri&$args;\n}',
  },
  { label: 'Slim', rule: phpFrontController },
  {
    label: bi('Vue / React / SPA 单页应用', 'Vue / React / SPA'),
    rule: 'location / {\n    try_files $uri $uri/ /index.html;\n}',
  },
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
          showSearch
          optionFilterProp="label"
          aria-label={translate('ui.false_static_template')}
          placeholder={translate('ui.select_common_rules')}
          value={selectedPreset}
          style={{ width: 260, maxWidth: '100%' }}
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
