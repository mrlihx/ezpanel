import { t as translate } from '../i18n';
import { Button, Result, Space } from 'antd';
import type { ReactNode } from 'react';
import { useNavigate } from 'react-router-dom';

export default function ApplicationInstallGuide({
  name,
  install,
  onDetect,
  description = translate(
    'ui.select_the_official_version_of_the_installation_at',
  ),
  installText = translate('ui.select_version_install', name),
  installDisabled,
  extra,
}: {
  name: string;
  install: string | (() => void);
  onDetect: () => void;
  description?: string;
  installText?: string;
  installDisabled?: boolean;
  extra?: ReactNode;
}) {
  const navigate = useNavigate();
  return (
    <Result
      status="info"
      title={translate('ui.not_detected_2', name)}
      subTitle={description}
      extra={
        <Space wrap>
          <Button
            type="primary"
            disabled={installDisabled}
            onClick={
              typeof install === 'string'
                ? () => void navigate(`/apps?install=${install}`)
                : install
            }
          >
            {installText}
          </Button>
          <Button onClick={onDetect}>{translate('ui.retest')}</Button>
          {extra}
        </Space>
      }
    />
  );
}
