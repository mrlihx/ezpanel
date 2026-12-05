import { t as translate } from '../../i18n';
import { Button, Space } from 'antd';
import ContentSizedTable from '../../components/ContentSizedTable';
import { type Registry } from '../../api/docker';
import { request } from '../../api/client';

import type { DockerPageState } from './useDockerPage';

export default function DockerRegistriesPanel({
  destroy,
  fixedActions,
  message,
  open,
  registryList,
  run,
}: Pick<
  DockerPageState,
  'destroy' | 'fixedActions' | 'message' | 'open' | 'registryList' | 'run'
>) {
  return (
    <>
      <Button
        type="primary"
        style={{ marginBottom: 16 }}
        onClick={() => open({ kind: 'registry' })}
      >
        {translate('ui.add_repository')}
      </Button>
      <ContentSizedTable
        fillColumn="address"
        growColumns={['name']}
        rowKey="id"
        loading={registryList.isLoading}
        dataSource={registryList.data}
        columns={[
          {
            title: translate('ui.repository_name'),
            dataIndex: 'name',
            width: 180,
          },
          {
            title: translate('ui.address'),
            dataIndex: 'address',
            width: 320,
            ellipsis: true,
          },
          {
            title: translate('ui.username'),
            dataIndex: 'username',
            width: 160,
            ellipsis: true,
          },
          { title: translate('ui.notes'), dataIndex: 'remark', width: 300 },
          {
            title: translate('ui.actions_2'),
            fixed: fixedActions,
            width: 260,
            render: (_, r: Registry) => (
              <Space>
                <Button
                  type="link"
                  onClick={() =>
                    run(async () => {
                      await request(`/api/docker/registries/${r.id}/test`, {
                        method: 'POST',
                      });
                      message.success(
                        translate('ui.registry_authentication_succeeded'),
                      );
                    })
                  }
                >
                  {translate('ui.test_connection')}
                </Button>
                <Button
                  type="link"
                  disabled={r.builtin}
                  onClick={() =>
                    open({
                      kind: 'registry',
                      id: r.id,
                      values: { ...r },
                    })
                  }
                >
                  {translate('ui.edit_3')}
                </Button>
                <Button
                  type="link"
                  danger
                  disabled={r.builtin}
                  onClick={() => destroy('registries', r.id, r.name)}
                >
                  {translate('ui.delete_3')}
                </Button>
              </Space>
            ),
          },
        ]}
      />
    </>
  );
}
