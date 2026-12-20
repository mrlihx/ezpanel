import { bi, t as translate } from '../../i18n';
import { useState } from 'react';
import { Button, Form, Input, Space } from 'antd';
import { FolderOpenOutlined } from '@ant-design/icons';
import DirectoryPicker from '../file/DirectoryPicker';
import { useNodeSiteRoot } from '../../hooks/useNodeSiteRoot';
export default function SiteDirectoryFields({
  showRoot,
  project = false,
}: {
  showRoot: boolean;
  project?: boolean;
}) {
  const [selecting, setSelecting] = useState(false);
  const form = Form.useFormInstance();
  const siteRoot = useNodeSiteRoot();
  return (
    <>
      <Form.Item
        name="name"
        label={
          project ? translate('ui.project_name') : translate('ui.site_name')
        }
        rules={[{ required: true, whitespace: true, max: 255 }]}
      >
        <Input maxLength={255} />
      </Form.Item>
      <Form.Item
        name="remark"
        label={translate('ui.notes')}
        rules={[{ max: 512 }]}
      >
        <Input maxLength={512} />
      </Form.Item>
      {showRoot && (
        <Form.Item
          label={
            project
              ? translate('ui.catalogue_of_items')
              : bi('网站根目录', 'Website Root')
          }
          required
        >
          <Space.Compact style={{ width: '100%' }}>
            <Form.Item name="root" noStyle rules={[{ required: true }]}>
              <Input />
            </Form.Item>
            <Button
              aria-label={translate('ui.select_directory')}
              icon={<FolderOpenOutlined />}
              onClick={() => setSelecting(true)}
            />
          </Space.Compact>
        </Form.Item>
      )}
      {selecting && (
        <DirectoryPicker
          initialPath={siteRoot}
          onSelect={(root) => {
            form.setFieldValue('root', root);
            setSelecting(false);
          }}
          onClose={() => setSelecting(false)}
        />
      )}
    </>
  );
}
