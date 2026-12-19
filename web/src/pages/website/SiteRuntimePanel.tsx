import { t as translate } from '../../i18n';
import SiteDirectoryFields from './SiteDirectoryFields';
import { Button, Form, Space } from 'antd';
import { type SiteInput } from '../../api/website';
import { LAYOUT } from '../../styles/tokens';
import RuntimeFields from './RuntimeFields';

import type { SiteSettingsState } from './SiteSettingsContent';

export default function SiteRuntimePanel({
  entryModule,
  id,
  manageable,
  pending,
  runtime,
  runtimeCallable,
  save,
  site,
}: Pick<
  SiteSettingsState,
  'entryModule' | 'id' | 'manageable' | 'pending' | 'runtimeCallable' | 'save'
> & {
  runtime: NonNullable<SiteSettingsState['runtime']>;
  site: NonNullable<SiteSettingsState['site']['data']>;
}) {
  const defaultLaunch =
    runtime === 'nodejs' ? 'script' : runtime === 'java' ? 'file' : 'command';
  const defaultPort =
    runtime === 'python'
      ? 8000
      : runtime === 'java'
        ? 8080
        : runtime === 'dotnet'
          ? 5000
          : 3000;
  return (
    <Form<
      Partial<SiteInput> & {
        runtimeEntryFile?: string;
        runtimeCallable?: string;
      }
    >
      key={site.updatedAt}
      layout="horizontal"
      labelCol={{ flex: LAYOUT.formLabelWidth }}
      wrapperCol={{ flex: 1 }}
      colon={false}
      initialValues={{
        ...site,
        runtimeLaunch:
          site.runtimeLaunch ||
          (site.runtimeConfigured ? 'command' : defaultLaunch),
        runtimeScript: site.runtimeScript || 'start',
        runtimePort:
          site.runtimePort ||
          (runtime === 'python' &&
          (site.runtimeLaunch === 'command' || !site.runtimeConfigured)
            ? undefined
            : defaultPort),
        runtimeHostPort:
          site.runtimeHostPort || site.runtimeMappedHostPort || undefined,
        runtimeExposePort: site.runtimeExposePort ?? false,
        runtimeEntryFile: entryModule
          ? `${entryModule.replaceAll('.', '/')}.py`
          : undefined,
        runtimeCallable,
      }}
      onFinish={({ runtimeEntryFile, runtimeCallable, ...values }) =>
        void save({
          ...values,
          runtimePort: values.runtimePort || 0,
          runtimeHostPort: !values.runtimePort
            ? 0
            : !site.runtimeHostPort &&
                values.runtimeHostPort === site.runtimeMappedHostPort
              ? 0
              : values.runtimeHostPort || 0,
          applyRuntimePort: true,
          runtimeEntry:
            runtime === 'python' && runtimeEntryFile
              ? `${runtimeEntryFile.slice(0, -3).replaceAll('/', '.')}:${runtimeCallable}`
              : (values.runtimeEntry ?? ''),
        })
      }
    >
      <SiteDirectoryFields showRoot project />
      <RuntimeFields
        runtime={runtime}
        projectRoot={site.root}
        siteId={id}
        savedEnvironment={site.runtimeEnvironment}
      />
      <Space wrap>
        <Button
          type="primary"
          htmlType="submit"
          loading={pending}
          disabled={!manageable}
        >
          {translate('ui.save_2')}
        </Button>
      </Space>
    </Form>
  );
}
