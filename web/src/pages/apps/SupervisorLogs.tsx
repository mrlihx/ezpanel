import { t as translate } from '../../i18n';
import { useState } from 'react';
import { Modal, Select, Tabs } from 'antd';
import { supervisorLogURL, type SupervisorProgram } from '../../api/supervisor';
import SoftwareLogContent from './SoftwareLogContent';
import { appSettingsModalStyles } from './ApplicationSettings';

export default function SupervisorLogs({
  program,
  onClose,
}: {
  program: SupervisorProgram;
  onClose: () => void;
}) {
  const [process, setProcess] = useState(program.processes[0]?.name);
  const [kind, setKind] = useState('stdout');
  return (
    <Modal
      open
      centered
      title={translate('ui.view_log_2', program.name)}
      width={1000}
      styles={appSettingsModalStyles}
      footer={null}
      onCancel={onClose}
      destroyOnHidden
    >
      {program.processes.length > 1 && (
        <Select
          aria-label={translate('ui.process')}
          value={process}
          onChange={setProcess}
          style={{ width: 240, marginBottom: 12 }}
          options={program.processes.map((row) => ({
            value: row.name,
            label: row.name,
          }))}
        />
      )}
      <Tabs
        activeKey={kind}
        onChange={setKind}
        items={[
          { key: 'stdout', label: translate('ui.runtime_logs') },
          { key: 'stderr', label: translate('ui.error_logs') },
        ]}
      />
      <SoftwareLogContent
        key={`${process}:${kind}`}
        url={supervisorLogURL(program.name, process, kind)}
      />
    </Modal>
  );
}
