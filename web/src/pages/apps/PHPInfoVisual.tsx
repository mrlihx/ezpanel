import { bi, t as translate } from '../../i18n';
import { useMemo, useState } from 'react';
import {
  Alert,
  Button,
  Descriptions,
  Modal,
  Skeleton,
  Space,
  Typography,
} from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { phpInfo } from '../../api/php';
import { SPACING } from '../../styles/tokens';

type ExtCheck = {
  label: string;
  matches: string[];
};

const extensionGroups: { title: string; items: ExtCheck[] }[] = [
  {
    title: bi('缓存器', 'Caching'),
    items: [
      { label: 'Zend OPcache', matches: ['zend opcache', 'opcache'] },
      { label: 'Redis', matches: ['redis'] },
      { label: 'Memcache', matches: ['memcache'] },
      { label: 'Memcached', matches: ['memcached'] },
      { label: 'apcu', matches: ['apcu'] },
      { label: 'xcache', matches: ['xcache'] },
    ],
  },
  {
    title: bi('加密解密库', 'Encryption & Encoding'),
    items: [
      { label: 'Zend Optimizer', matches: ['zend optimizer'] },
      { label: 'Zend Guard Loader', matches: ['zend guard loader'] },
      { label: 'ionCube Loader', matches: ['ioncube loader', 'ioncube'] },
      { label: 'SourceGuardian', matches: ['sourceguardian'] },
      { label: 'Mcrypt', matches: ['mcrypt'] },
      { label: 'OpenSSL', matches: ['openssl'] },
      { label: 'Iconv', matches: ['iconv'] },
    ],
  },
  {
    title: bi('数据库驱动', 'Database Drivers'),
    items: [
      { label: 'MySQL', matches: ['mysql'] },
      { label: 'MySQLi', matches: ['mysqli'] },
      { label: 'PDO-MySQL', matches: ['pdo_mysql'] },
      { label: 'SqlServer', matches: ['sqlsrv', 'mssql'] },
      { label: 'PDO-SqlServer', matches: ['pdo_sqlsrv', 'pdo_dblib'] },
      { label: 'Sqlite3', matches: ['sqlite3'] },
      { label: 'PDO-Sqlite', matches: ['pdo_sqlite'] },
      { label: 'PgSQL', matches: ['pgsql'] },
      { label: 'PDO-PgSQL', matches: ['pdo_pgsql'] },
      { label: 'MongoDB', matches: ['mongodb', 'mongo'] },
    ],
  },
  {
    title: bi('网络通信库', 'Networking'),
    items: [
      { label: 'cURL', matches: ['curl'] },
      { label: 'Swoole', matches: ['swoole'] },
      { label: 'Sockets', matches: ['sockets'] },
    ],
  },
  {
    title: bi('文件和字符串处理库', 'Files & Strings'),
    items: [
      { label: 'Xmlrpc', matches: ['xmlrpc'] },
      { label: 'FileInfo', matches: ['fileinfo'] },
      { label: 'Ftp', matches: ['ftp'] },
      { label: 'Mbstring', matches: ['mbstring'] },
      { label: 'bz2', matches: ['bz2'] },
      { label: 'xsl', matches: ['xsl'] },
    ],
  },
  {
    title: bi('图片处理库', 'Image Processing'),
    items: [
      { label: 'EXIF', matches: ['exif'] },
      { label: 'GD library', matches: ['gd'] },
      { label: 'ImageMagick', matches: ['imagick'] },
    ],
  },
  {
    title: bi('其它第三方库', 'Other Extensions'),
    items: [
      { label: 'xDebug', matches: ['xdebug'] },
      { label: 'phalcon', matches: ['phalcon'] },
      { label: 'yaf', matches: ['yaf'] },
    ],
  },
];

function StatusBadge({ enabled }: { enabled: boolean }) {
  return (
    <span style={{ color: enabled ? '#16a34a' : '#dc2626', fontWeight: 500 }}>
      {enabled ? 'yes' : 'no'}
    </span>
  );
}

export default function PHPInfoVisual({ id }: { id: string }) {
  const [htmlOpen, setHtmlOpen] = useState(false);
  const query = useQuery({
    queryKey: ['php-info-detail', id],
    queryFn: () => phpInfo(id),
  });

  const extSet = useMemo(
    () =>
      new Set(
        (query.data?.loadedExtensions ?? []).map((name) => name.toLowerCase()),
      ),
    [query.data?.loadedExtensions],
  );

  const hasExt = (matches: string[]) => matches.some((m) => extSet.has(m));

  return (
    <>
      <Space direction="vertical" style={{ width: '100%' }} size={SPACING.md}>
        <div className="app-settings-toolbar">
          <Button
            disabled={!query.data?.html}
            onClick={() => setHtmlOpen(true)}
          >
            {bi('查看 phpinfo', 'View phpinfo')}
          </Button>
          <Button
            icon={<ReloadOutlined />}
            loading={query.isFetching}
            onClick={() => void query.refetch()}
          >
            {translate('ui.refresh_2')}
          </Button>
        </div>
        {query.error && <Alert type="error" message={query.error.message} />}
        {query.isPending ? (
          <Skeleton active />
        ) : (
          query.data && (
            <Space
              direction="vertical"
              style={{ width: '100%' }}
              size={SPACING.md}
            >
              <div>
                <Typography.Text
                  strong
                  style={{ display: 'block', marginBottom: 8 }}
                >
                  {bi('基本信息', 'Basic Information')}
                </Typography.Text>
                <Descriptions
                  className="phpinfo-descriptions"
                  bordered
                  size="small"
                  column={2}
                  styles={{
                    label: { width: '21%', whiteSpace: 'nowrap' },
                    content: { width: '29%', wordBreak: 'break-word' },
                  }}
                >
                  <Descriptions.Item label={bi('PHP 版本', 'PHP Version')}>
                    {query.data.version || '—'}
                  </Descriptions.Item>
                  <Descriptions.Item label={bi('安装位置', 'Install Path')}>
                    {query.data.installDir || '—'}
                  </Descriptions.Item>
                  <Descriptions.Item label="php.ini" span={2}>
                    {query.data.phpIni || '—'}
                  </Descriptions.Item>
                  <Descriptions.Item label="memory_limit">
                    {query.data.memoryLimit || '—'}
                  </Descriptions.Item>
                  <Descriptions.Item label="upload_max_filesize">
                    {query.data.uploadMaxFilesize || '—'}
                  </Descriptions.Item>
                  <Descriptions.Item label="post_max_size">
                    {query.data.postMaxSize || '—'}
                  </Descriptions.Item>
                  <Descriptions.Item label="date.timezone">
                    {query.data.timezone || '—'}
                  </Descriptions.Item>
                  <Descriptions.Item
                    label={bi('已加载', 'Loaded Extensions')}
                    span={2}
                  >
                    <span style={{ lineHeight: 1.7, wordBreak: 'break-word' }}>
                      {(query.data.loadedExtensions ?? []).join(' ') || '—'}
                    </span>
                  </Descriptions.Item>
                </Descriptions>
              </div>
              {extensionGroups.map((group) => (
                <div key={group.title}>
                  <Typography.Text
                    strong
                    style={{ display: 'block', marginBottom: 8 }}
                  >
                    {group.title}
                  </Typography.Text>
                  <Descriptions
                    className="phpinfo-descriptions"
                    bordered
                    size="small"
                    column={3}
                    styles={{
                      label: { width: '24%', whiteSpace: 'nowrap' },
                      content: { width: '9.33%', whiteSpace: 'nowrap' },
                    }}
                  >
                    {group.items.map((item, idx) => {
                      const isLast = idx === group.items.length - 1;
                      const rem = group.items.length % 3;
                      const span = isLast && rem !== 0 ? 4 - rem : 1;
                      return (
                        <Descriptions.Item
                          key={item.label}
                          label={item.label}
                          span={span}
                        >
                          <StatusBadge enabled={hasExt(item.matches)} />
                        </Descriptions.Item>
                      );
                    })}
                  </Descriptions>
                </div>
              ))}
            </Space>
          )
        )}
      </Space>
      <Modal
        open={htmlOpen}
        centered
        title="phpInfo"
        width="min(1100px, 94vw)"
        footer={null}
        onCancel={() => setHtmlOpen(false)}
        destroyOnHidden
      >
        <iframe
          title="phpinfo"
          sandbox=""
          srcDoc={query.data?.html ?? ''}
          style={{
            width: '100%',
            height: '74dvh',
            border: '1px solid rgba(128,128,128,0.2)',
            borderRadius: 6,
            background: '#fff',
          }}
        />
      </Modal>
    </>
  );
}
