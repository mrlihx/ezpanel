import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useState } from 'react';
import { Alert, Button, Space, Switch, Tabs } from 'antd';
import { request } from '../../api/client';
import ContentSizedTable from '../../components/ContentSizedTable';
import { formatTime } from '../../utils/format';
import LogText from '../../components/LogText';
import type { ToolboxPageState } from './index';

export default function ToolAuditPanel({
  audit,
  auditPage,
  busy,
  confirm,
  save,
  setAuditPage,
  setTaskId,
}: Pick<
  ToolboxPageState,
  | 'audit'
  | 'auditPage'
  | 'busy'
  | 'confirm'
  | 'save'
  | 'setAuditPage'
  | 'setTaskId'
>) {
  const [installing, setInstalling] = useState(false);
  return (
    <div className="tool-audit-panel">
      {audit.data && (
        <>
          <Alert
            type="info"
            message={translate(
              'ui.panel_operations_audit_log_terminal_sessions_and_toolbox',
            )}
          />
          <Space wrap>
            {!audit.data.installed ? (
              <Button
                loading={installing}
                disabled={busy || installing}
                onClick={async () => {
                  setInstalling(true);
                  try {
                    const r = await request<{ taskId: string }>(
                      '/api/toolbox/audit/setup',
                      { method: 'POST' },
                    );
                    setTaskId(r.taskId);
                  } finally {
                    setInstalling(false);
                  }
                }}
              >
                {translate('ui.install_auditd')}
              </Button>
            ) : (
              <Space>
                {translate('ui.system_command_audit')}
                <Switch
                  checked={audit.data.enabled}
                  loading={busy}
                  onChange={(enabled) =>
                    confirm(
                      enabled
                        ? t('ui.enable_command_auditing')
                        : t('ui.disable_command_auditing'),
                      enabled
                        ? t(
                            'ui.command_auditing_records_launches_and_arguments_for_new',
                          )
                        : t(
                            'ui.ezpanel_removes_its_audit_rules_and_keeps_existing',
                          ),
                      () => save('audit', { enabled }),
                    )
                  }
                />
              </Space>
            )}
            <Button onClick={() => void audit.refetch()}>
              {translate('ui.refresh_2')}
            </Button>
          </Space>
          <Tabs
            className="tool-audit-tabs"
            items={[
              {
                key: 'panel',
                label: translate('ui.panel_operations'),
                children: (
                  <ContentSizedTable
                    fillColumn="target"
                    rowKey="id"
                    size="small"
                    dataSource={audit.data.list}
                    pagination={{
                      current: auditPage,
                      pageSize: 20,
                      total: audit.data.total,
                      onChange: setAuditPage,
                    }}
                    columns={[
                      {
                        title: translate('ui.time_2'),
                        dataIndex: 'createdAt',
                        render: formatTime,
                      },
                      { title: translate('ui.user'), dataIndex: 'username' },
                      { title: translate('ui.source_ip_2'), dataIndex: 'ip' },
                      { title: translate('ui.actions_2'), dataIndex: 'action' },
                      { title: translate('ui.objective'), dataIndex: 'target' },
                      {
                        title: translate('ui.result'),
                        render: (_, r) =>
                          r.success
                            ? translate('ui.success')
                            : r.errorMsg || translate('ui.failed'),
                      },
                    ]}
                  />
                ),
              },
              {
                key: 'system',
                label: translate('ui.system_command'),
                children: (
                  <LogText className="tool-audit-output">
                    {audit.data.content ||
                      translate(
                        'ui.there_is_no_systematic_command_record_after_commission',
                      )}
                  </LogText>
                ),
              },
            ]}
          />
        </>
      )}
    </div>
  );
}
