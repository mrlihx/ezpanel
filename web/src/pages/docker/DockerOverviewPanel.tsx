import { t as translate } from '../../i18n';
import {
  Card,
  Col,
  Descriptions,
  Empty,
  Row,
  Skeleton,
  Statistic,
  Typography,
} from 'antd';
import { formatSize } from '../../utils/format';

import type { DockerPageState } from './useDockerPage';

export default function DockerOverviewPanel({
  containerBytes,
  networkList,
  online,
  overview,
  space,
  usage,
  volumeBytes,
}: Pick<
  DockerPageState,
  | 'containerBytes'
  | 'networkList'
  | 'online'
  | 'overview'
  | 'space'
  | 'usage'
  | 'volumeBytes'
>) {
  return overview.isPending ? (
    <Skeleton active />
  ) : online && overview.data?.info ? (
    <>
      <Row gutter={[16, 16]} style={{ marginBottom: 24 }}>
        {[
          {
            label: translate('ui.number_of_containers'),
            value: overview.data.info.Containers,
            bytes: containerBytes,
            caption: translate('ui.writing_layer_occupations'),
          },
          {
            label: translate('ui.running_2'),
            value: overview.data.info.ContainersRunning,
          },
          {
            label: translate('ui.stopped'),
            value: overview.data.info.ContainersStopped,
          },
          {
            label: translate('ui.number_of_images'),
            value: overview.data.info.Images,
            bytes: usage?.LayersSize,
            caption: translate('ui.image_layer_occupation'),
          },
          {
            label: translate('ui.number_of_networks'),
            value: networkList.data?.length ?? '—',
          },
          {
            label: translate('ui.number_of_storage_volumes'),
            value: usage?.Volumes?.length ?? '—',
            bytes: volumeBytes,
            caption: translate('ui.data_occupancy'),
          },
        ].map((item) => (
          <Col xs={12} md={8} xl={4} key={item.label}>
            <Card size="small" style={{ height: '100%' }}>
              <Statistic title={item.label} value={item.value} />
              <Typography.Text
                type="secondary"
                style={{
                  display: 'block',
                  minHeight: 22,
                  marginTop: 8,
                }}
              >
                {item.caption ? `${item.caption}：${space(item.bytes)}` : ' '}
              </Typography.Text>
            </Card>
          </Col>
        ))}
      </Row>
      <Descriptions
        bordered
        column={{ xs: 1, md: 2 }}
        items={[
          {
            key: 'dockerVersion',
            label: translate('ui.docker_version'),
            children:
              overview.data.version?.Version ??
              overview.data.info.ServerVersion,
          },
          {
            key: 'apiVersion',
            label: translate('ui.api_version'),
            children: overview.data.version?.ApiVersion ?? '—',
          },
          {
            key: 'name',
            label: translate('ui.host'),
            children: overview.data.info.Name,
          },
          {
            key: 'os',
            label: translate('ui.operating_systems'),
            children: overview.data.info.OperatingSystem,
          },
          {
            key: 'cpu',
            label: 'CPU',
            children: overview.data.info.NCPU,
          },
          {
            key: 'mem',
            label: translate('ui.memory'),
            children: formatSize(overview.data.info.MemTotal),
          },
          {
            key: 'root',
            label: translate('ui.data_directory'),
            children: overview.data.info.DockerRootDir,
          },
          {
            key: 'driver',
            label: translate('ui.storage_drive'),
            children: overview.data.info.Driver,
          },
          {
            key: 'arch',
            label: translate('ui.structure'),
            children: overview.data.info.Architecture,
          },
          {
            key: 'size',
            label: translate('ui.image_layer_occupation'),
            children: formatSize(overview.data.usage?.LayersSize ?? 0),
          },
        ]}
      />
    </>
  ) : (
    <Empty
      description={translate(
        'ui.view_the_overview_after_installing_and_starting_docker',
      )}
    />
  );
}
