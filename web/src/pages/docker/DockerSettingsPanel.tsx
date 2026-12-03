import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  Button,
  Card,
  Form,
  Input,
  Skeleton,
  Space,
  Switch,
  Typography,
} from 'antd';
import {
  getDockerAppStoreSource,
  saveDockerAppStoreSource,
  type DockerAppStoreSource,
} from '../../api/docker';
import { applicationService, saveApplicationGuard } from '../../api/software';
import DockerSettings from './DockerSettings';
import './DockerSettingsPanel.css';

import type { DockerPageState } from './useDockerPage';

export default function DockerSettingsPanel({
  busy,
  guard,
  message,
  modal,
  online,
  overview,
  run,
  settingsRoute,
}: Pick<
  DockerPageState,
  | 'busy'
  | 'guard'
  | 'message'
  | 'modal'
  | 'online'
  | 'overview'
  | 'run'
  | 'settingsRoute'
>) {
  const client = useQueryClient();
  const [catalogForm] = Form.useForm<DockerAppStoreSource>();
  const sourceKey = ['docker-appstore-source'];
  const source = useQuery({
    queryKey: sourceKey,
    queryFn: getDockerAppStoreSource,
  });
  const saveSource = useMutation({
    mutationFn: saveDockerAppStoreSource,
    onSuccess: (saved) => {
      client.setQueryData(sourceKey, saved);
      catalogForm.setFieldsValue(saved);
      void client.invalidateQueries({ queryKey: ['docker-appstore'] });
      void message.success('应用商店地址已保存');
    },
  });

  return (
    <Space direction="vertical" size="large" style={{ width: '100%' }}>
      <Space wrap>
        <Button
          disabled={!overview.data?.installed || online || busy}
          onClick={() => run(() => applicationService('docker', 'start'))}
        >
          启动
        </Button>
        <Button
          disabled={!online || busy}
          onClick={() =>
            modal.confirm({
              title: '停止Docker服务？',
              content: '依赖Docker的服务可能中断。',
              onOk: () => run(() => applicationService('docker', 'stop')),
            })
          }
        >
          停止
        </Button>
        <Button
          disabled={!overview.data?.installed || busy}
          onClick={() =>
            modal.confirm({
              title: '重启Docker服务？',
              content: '未配置live-restore的容器可能中断。',
              onOk: () => run(() => applicationService('docker', 'restart')),
            })
          }
        >
          重启
        </Button>
        <Button
          disabled={!online || busy}
          onClick={() =>
            run(async () => {
              await applicationService('docker', 'reload');
              message.success('已发起 Docker 配置重载');
            })
          }
        >
          重载配置
        </Button>
        <Typography.Text>进程守护</Typography.Text>
        <Switch
          disabled={!guard.data || busy}
          checked={guard.data?.enabled}
          onChange={(enabled) =>
            run(() =>
              saveApplicationGuard(
                'docker',
                enabled,
                guard.data!.restartSeconds,
              ),
            )
          }
        />
      </Space>
      <DockerSettings
        tab={settingsRoute.tab}
        setTab={settingsRoute.selectTab}
        installed={!!overview.data?.installed}
        busy={busy}
        run={run}
      />
      <Card size="small" title="应用商店">
        {source.isPending && <Skeleton active paragraph={{ rows: 2 }} />}
        {source.isError && (
          <Alert
            type="error"
            showIcon
            message={source.error.message}
            action={
              <Button size="small" onClick={() => void source.refetch()}>
                重试
              </Button>
            }
          />
        )}
        {source.data && (
          <Form
            form={catalogForm}
            className="docker-catalog-form"
            layout="horizontal"
            labelAlign="left"
            labelWrap
            colon={false}
            initialValues={source.data}
            disabled={saveSource.isPending}
            onFinish={(values: DockerAppStoreSource) =>
              saveSource.mutate(values)
            }
          >
            <Form.Item
              name="url"
              label="应用商店 API 地址"
              extra="填写签名目录文件的 HTTPS 下载地址。留空使用官方目录。"
            >
              <Input
                placeholder="https://example.com/catalog.json"
                allowClear
              />
            </Form.Item>
            <Form.Item
              name="publicKey"
              label="目录签名公钥"
              extra="使用目录发布方的 Ed25519 公钥（PEM 格式）。"
            >
              <Input.TextArea
                rows={4}
                spellCheck={false}
                placeholder="-----BEGIN PUBLIC KEY-----"
              />
            </Form.Item>
            <div className="docker-catalog-actions">
              <Button
                type="primary"
                htmlType="submit"
                loading={saveSource.isPending}
              >
                保存
              </Button>
            </div>
          </Form>
        )}
      </Card>
    </Space>
  );
}
