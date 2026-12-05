import { t as translate } from '../../i18n';
import { firewallRuleNames } from './firewallLabels';
import { Button, Input, Modal, Typography, Upload } from 'antd';
import { LAYOUT } from '../../styles/tokens';
import { importFirewallRules, type FirewallRule } from '../../api/security';

import type { FirewallPageState } from './Firewall';

export default function FirewallRuleImport({
  importing,
  json,
  kind,
  message,
  query,
  setImporting,
  setJSON,
  setWorking,
  working,
}: Pick<
  FirewallPageState,
  | 'importing'
  | 'json'
  | 'kind'
  | 'message'
  | 'query'
  | 'setImporting'
  | 'setJSON'
  | 'setWorking'
  | 'working'
>) {
  return (
    <Modal
      open={importing}
      title={translate('ui.import_4', firewallRuleNames[kind])}
      width={LAYOUT.shellWidth}
      maskClosable={false}
      confirmLoading={working}
      onCancel={() => setImporting(false)}
      onOk={async () => {
        let data: FirewallRule[];
        try {
          data = JSON.parse(json);
        } catch {
          void message.error(translate('ui.enter_a_valid_json_array'));
          return;
        }
        if (!Array.isArray(data)) {
          void message.error(translate('ui.rules_must_be_a_json_array'));
          return;
        }
        setWorking(true);
        try {
          await importFirewallRules(kind, data);
          setImporting(false);
          await query.refetch();
          message.success(translate('ui.rules_imported'));
        } finally {
          setWorking(false);
        }
      }}
    >
      <Typography.Paragraph>
        {translate('ui.uploading_the_corresponding_type_of_json_file_exported')}
      </Typography.Paragraph>
      <Upload
        accept=".json"
        showUploadList={false}
        beforeUpload={async (file) => {
          if (file.size > 2 * 1024 * 1024) {
            void message.error(translate('ui.file_must_be_2_mib_or_smaller'));
            return false;
          }
          setJSON(await file.text());
          return false;
        }}
      >
        <Button style={{ marginBottom: 12 }}>
          {translate('ui.select_rule_file')}
        </Button>
      </Upload>
      <Input.TextArea
        rows={12}
        value={json}
        onChange={(event) => setJSON(event.target.value)}
      />
    </Modal>
  );
}
