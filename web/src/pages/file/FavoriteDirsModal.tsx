import { t as translate } from '../../i18n';
import { t } from '../../i18n';
import { useCallback, useEffect, useState } from 'react';
import {
  App,
  Button,
  Form,
  Input,
  Modal,
  Popconfirm,
  Space,
  Table,
  Tooltip,
  Typography,
} from 'antd';
import { ArrowDown, ArrowUp, FolderOpen, Plus, Trash2 } from 'lucide-react';
import { LOCAL_NODE_ID, useNodeStore } from '../../stores/node';
import DirectoryPicker from './DirectoryPicker';

export type FavoriteDir = {
  name: string;
  path: string;
};

export const DEFAULT_FAVORITE_DIRS: FavoriteDir[] = [
  { name: '根目录', path: '/' },
  { name: '网站目录', path: '/www' },
  { name: '配置目录', path: '/etc' },
  { name: '主目录', path: '/root' },
  { name: '临时目录', path: '/tmp' },
];

export function favoriteDirLabel({ path, name }: FavoriteDir): string {
  switch (path) {
    case '/':
      return name === '根目录' ? t('ui.root_directory') : name;
    case '/www':
      return name === '网站目录' ? t('ui.website_directory') : name;
    case '/etc':
      return name === '配置目录' ? t('ui.configuration_directory') : name;
    case '/root':
      return name === '主目录' ? t('ui.home_directory') : name;
    case '/tmp':
      return name === '临时目录' ? t('ui.temporary_directory') : name;
    default:
      return name;
  }
}

const FAVORITE_DIRS_STORAGE_KEY = 'ezpanel:file-favorite-dirs';
const FAVORITE_DIRS_EVENT = 'ezpanel:file-favorite-dirs-changed';

function favoriteDirsStorageKey(nodeId?: string): string {
  const id = (nodeId ?? useNodeStore.getState().activeNodeId).trim();
  return !id || id === LOCAL_NODE_ID
    ? FAVORITE_DIRS_STORAGE_KEY
    : `${FAVORITE_DIRS_STORAGE_KEY}:${id}`;
}

export function normalizeFavoritePath(raw: string): string {
  const trimmed = raw.trim().replace(/\/+/g, '/');
  if (!trimmed || trimmed === '/') return '/';
  return trimmed.replace(/\/+$/, '') || '/';
}

export function loadFavoriteDirs(nodeId?: string): FavoriteDir[] {
  try {
    const raw = window.localStorage.getItem(favoriteDirsStorageKey(nodeId));
    if (!raw) return DEFAULT_FAVORITE_DIRS;
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return DEFAULT_FAVORITE_DIRS;
    const seen = new Set<string>();
    const valid: FavoriteDir[] = [];
    for (const item of parsed) {
      if (
        item &&
        typeof item === 'object' &&
        'name' in item &&
        'path' in item &&
        typeof item.name === 'string' &&
        typeof item.path === 'string' &&
        item.path.startsWith('/')
      ) {
        const path = normalizeFavoritePath(item.path);
        if (seen.has(path)) continue;
        seen.add(path);
        valid.push({
          name:
            item.name.trim() ||
            path.split('/').filter(Boolean).pop() ||
            '根目录',
          path,
        });
      }
    }
    return valid;
  } catch {
    return DEFAULT_FAVORITE_DIRS;
  }
}

export function saveFavoriteDirs(dirs: FavoriteDir[], nodeId?: string): void {
  try {
    window.localStorage.setItem(
      favoriteDirsStorageKey(nodeId),
      JSON.stringify(dirs),
    );
    window.dispatchEvent(new Event(FAVORITE_DIRS_EVENT));
  } catch {
    // ignore storage write errors
  }
}

export function useFavoriteDirs() {
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const [state, setState] = useState<{
    nodeId: string;
    dirs: FavoriteDir[];
  }>(() => ({
    nodeId: activeNodeId,
    dirs: loadFavoriteDirs(activeNodeId),
  }));
  const dirs =
    state.nodeId === activeNodeId ? state.dirs : loadFavoriteDirs(activeNodeId);

  useEffect(() => {
    const sync = () =>
      setState({
        nodeId: activeNodeId,
        dirs: loadFavoriteDirs(activeNodeId),
      });
    window.addEventListener(FAVORITE_DIRS_EVENT, sync);
    window.addEventListener('storage', sync);
    return () => {
      window.removeEventListener(FAVORITE_DIRS_EVENT, sync);
      window.removeEventListener('storage', sync);
    };
  }, [activeNodeId]);

  const addDir = useCallback(
    (name: string, rawPath: string): 'added' | 'duplicate' => {
      const path = normalizeFavoritePath(rawPath);
      const current = loadFavoriteDirs(activeNodeId);
      if (current.some((item) => normalizeFavoritePath(item.path) === path)) {
        return 'duplicate';
      }
      const label =
        name.trim() || path.split('/').filter(Boolean).pop() || '根目录';
      const next = [...current, { name: label, path }];
      saveFavoriteDirs(next, activeNodeId);
      setState({ nodeId: activeNodeId, dirs: next });
      return 'added';
    },
    [activeNodeId],
  );

  const removeDir = useCallback(
    (rawPath: string) => {
      const path = normalizeFavoritePath(rawPath);
      const next = loadFavoriteDirs(activeNodeId).filter(
        (item) => normalizeFavoritePath(item.path) !== path,
      );
      saveFavoriteDirs(next, activeNodeId);
      setState({ nodeId: activeNodeId, dirs: next });
    },
    [activeNodeId],
  );

  const moveDir = useCallback(
    (index: number, delta: -1 | 1) => {
      const current = loadFavoriteDirs(activeNodeId);
      const target = index + delta;
      if (index < 0 || target < 0 || target >= current.length) return;
      const next = [...current];
      [next[index], next[target]] = [next[target], next[index]];
      saveFavoriteDirs(next, activeNodeId);
      setState({ nodeId: activeNodeId, dirs: next });
    },
    [activeNodeId],
  );

  const resetDirs = useCallback(() => {
    saveFavoriteDirs(DEFAULT_FAVORITE_DIRS, activeNodeId);
    setState({ nodeId: activeNodeId, dirs: DEFAULT_FAVORITE_DIRS });
  }, [activeNodeId]);

  return { dirs, addDir, removeDir, moveDir, resetDirs };
}

export default function FavoriteDirsModal({
  open,
  currentPath,
  onClose,
  onNavigate,
}: {
  open: boolean;
  currentPath: string;
  onClose: () => void;
  onNavigate: (path: string) => void;
}) {
  const { message } = App.useApp();
  const { dirs, addDir, removeDir, moveDir, resetDirs } = useFavoriteDirs();
  const [form] = Form.useForm<{ name: string; path: string }>();
  const [pickingDir, setPickingDir] = useState(false);

  const handleAdd = (values: { name: string; path: string }) => {
    const normalized = normalizeFavoritePath(values.path);
    const status = addDir(values.name, normalized);
    if (status === 'duplicate') {
      void message.info(
        translate('ui.the_directory_is_already_in_common_directory'),
      );
      return;
    }
    void message.success(
      translate('ui.added_common_directory', values.name.trim() || normalized),
    );
    form.resetFields();
  };

  return (
    <>
      <Modal
        open={open}
        title={translate('ui.manage_common_directories')}
        width={680}
        onCancel={onClose}
        footer={[
          <Popconfirm
            key="reset"
            title={translate('ui.restore_default_common_directory')}
            description={translate('ui.resets_to_the_system_s_default_list_of')}
            okText={translate('ui.restore_2')}
            cancelText={translate('ui.cancel_2')}
            onConfirm={() => {
              resetDirs();
              void message.success(
                translate('ui.default_favorite_directories_restored'),
              );
            }}
          >
            <Button>{translate('ui.restore_default')}</Button>
          </Popconfirm>,
          <Button key="close" type="primary" onClick={onClose}>
            {translate('ui.close_2')}
          </Button>,
        ]}
        destroyOnClose
      >
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ span: 4 }}
          wrapperCol={{ span: 20 }}
          colon={false}
          style={{ marginTop: 16 }}
          onFinish={handleAdd}
        >
          <Form.Item
            name="name"
            label={translate('ui.directory_name')}
            rules={[
              {
                required: true,
                whitespace: true,
                message: translate('ui.please_enter_a_directory_name'),
              },
            ]}
          >
            <Input
              maxLength={64}
              placeholder={translate('ui.for_example_website_catalogue')}
            />
          </Form.Item>
          <Form.Item
            name="path"
            label={translate('ui.directory_path')}
            rules={[
              {
                required: true,
                whitespace: true,
                message: translate('ui.please_enter_a_directory_path'),
              },
              {
                validator: (_, value: string) =>
                  !value || value.trim().startsWith('/')
                    ? Promise.resolve()
                    : Promise.reject(
                        new Error(
                          translate(
                            'ui.please_enter_an_absolute_path_starting_with',
                          ),
                        ),
                      ),
              },
            ]}
          >
            <Input
              placeholder={translate('ui.for_example_www_wwwroot')}
              addonAfter={
                <Button
                  type="text"
                  size="small"
                  icon={<FolderOpen size={15} strokeWidth={1.85} />}
                  aria-label={translate('ui.select_directory')}
                  onClick={() => setPickingDir(true)}
                />
              }
            />
          </Form.Item>
          <Form.Item wrapperCol={{ offset: 4, span: 20 }}>
            <Button
              type="primary"
              htmlType="submit"
              icon={<Plus size={14} strokeWidth={2} />}
            >
              {translate('ui.add_common_directory')}
            </Button>
          </Form.Item>
        </Form>

        <Table<FavoriteDir>
          size="small"
          rowKey="path"
          dataSource={dirs}
          pagination={false}
          scroll={{ y: 300 }}
          locale={{
            emptyText: translate(
              'ui.no_common_directory_at_this_time_please_add',
            ),
          }}
          columns={[
            {
              title: translate('ui.name'),
              dataIndex: 'name',
              width: 160,
              ellipsis: true,
              render: (_, dir) => (
                <Typography.Text strong>
                  {favoriteDirLabel(dir)}
                </Typography.Text>
              ),
            },
            {
              title: translate('ui.path'),
              dataIndex: 'path',
              ellipsis: true,
              render: (dirPath: string) => (
                <Button
                  type="link"
                  size="small"
                  style={{ padding: 0 }}
                  onClick={() => onNavigate(dirPath)}
                >
                  {dirPath}
                </Button>
              ),
            },
            {
              title: translate('ui.actions_2'),
              width: 132,
              align: 'right',
              render: (_, row, index) => (
                <Space size={2}>
                  <Tooltip title={translate('ui.move_up')}>
                    <Button
                      type="text"
                      size="small"
                      aria-label={translate('ui.move_up')}
                      disabled={index === 0}
                      icon={<ArrowUp size={14} />}
                      onClick={() => moveDir(index, -1)}
                    />
                  </Tooltip>
                  <Tooltip title={translate('ui.move_down')}>
                    <Button
                      type="text"
                      size="small"
                      aria-label={translate('ui.move_down')}
                      disabled={index === dirs.length - 1}
                      icon={<ArrowDown size={14} />}
                      onClick={() => moveDir(index, 1)}
                    />
                  </Tooltip>
                  <Tooltip title={translate('ui.delete_3')}>
                    <Button
                      type="text"
                      size="small"
                      danger
                      aria-label={translate('ui.delete_3')}
                      icon={<Trash2 size={14} />}
                      onClick={() => {
                        removeDir(row.path);
                        void message.success(translate('ui.removed', row.name));
                      }}
                    />
                  </Tooltip>
                </Space>
              ),
            },
          ]}
        />
      </Modal>

      {pickingDir && (
        <DirectoryPicker
          initialPath={String(form.getFieldValue('path') || currentPath || '/')}
          onClose={() => setPickingDir(false)}
          onSelect={(selected) => {
            form.setFieldValue('path', selected);
            if (!form.getFieldValue('name')) {
              const base =
                selected.split('/').filter(Boolean).pop() || '根目录';
              form.setFieldValue('name', base);
            }
            setPickingDir(false);
          }}
        />
      )}
    </>
  );
}
