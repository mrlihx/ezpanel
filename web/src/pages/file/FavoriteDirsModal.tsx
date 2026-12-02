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

const FAVORITE_DIRS_STORAGE_KEY = 'ezpanel:file-favorite-dirs';
const FAVORITE_DIRS_EVENT = 'ezpanel:file-favorite-dirs-changed';

export function normalizeFavoritePath(raw: string): string {
  const trimmed = raw.trim().replace(/\/+/g, '/');
  if (!trimmed || trimmed === '/') return '/';
  return trimmed.replace(/\/+$/, '') || '/';
}

export function loadFavoriteDirs(): FavoriteDir[] {
  try {
    const raw = window.localStorage.getItem(FAVORITE_DIRS_STORAGE_KEY);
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

export function saveFavoriteDirs(dirs: FavoriteDir[]): void {
  try {
    window.localStorage.setItem(
      FAVORITE_DIRS_STORAGE_KEY,
      JSON.stringify(dirs),
    );
    window.dispatchEvent(new Event(FAVORITE_DIRS_EVENT));
  } catch {
    // ignore storage write errors
  }
}

export function useFavoriteDirs() {
  const [dirs, setDirs] = useState<FavoriteDir[]>(loadFavoriteDirs);

  useEffect(() => {
    const sync = () => setDirs(loadFavoriteDirs());
    window.addEventListener(FAVORITE_DIRS_EVENT, sync);
    window.addEventListener('storage', sync);
    return () => {
      window.removeEventListener(FAVORITE_DIRS_EVENT, sync);
      window.removeEventListener('storage', sync);
    };
  }, []);

  const addDir = useCallback(
    (name: string, rawPath: string): 'added' | 'duplicate' => {
      const path = normalizeFavoritePath(rawPath);
      const current = loadFavoriteDirs();
      if (current.some((item) => normalizeFavoritePath(item.path) === path)) {
        return 'duplicate';
      }
      const label =
        name.trim() || path.split('/').filter(Boolean).pop() || '根目录';
      const next = [...current, { name: label, path }];
      saveFavoriteDirs(next);
      setDirs(next);
      return 'added';
    },
    [],
  );

  const removeDir = useCallback((rawPath: string) => {
    const path = normalizeFavoritePath(rawPath);
    const next = loadFavoriteDirs().filter(
      (item) => normalizeFavoritePath(item.path) !== path,
    );
    saveFavoriteDirs(next);
    setDirs(next);
  }, []);

  const moveDir = useCallback((index: number, delta: -1 | 1) => {
    const current = loadFavoriteDirs();
    const target = index + delta;
    if (index < 0 || target < 0 || target >= current.length) return;
    const next = [...current];
    [next[index], next[target]] = [next[target], next[index]];
    saveFavoriteDirs(next);
    setDirs(next);
  }, []);

  const resetDirs = useCallback(() => {
    saveFavoriteDirs(DEFAULT_FAVORITE_DIRS);
    setDirs(DEFAULT_FAVORITE_DIRS);
  }, []);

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
      void message.info('该目录已在常用目录中');
      return;
    }
    void message.success(
      `已添加常用目录「${values.name.trim() || normalized}」`,
    );
    form.resetFields();
  };

  return (
    <>
      <Modal
        open={open}
        title="管理常用目录"
        width={680}
        onCancel={onClose}
        footer={[
          <Popconfirm
            key="reset"
            title="恢复默认常用目录？"
            description="将重置为系统默认常用目录列表。"
            okText="恢复"
            cancelText="取消"
            onConfirm={() => {
              resetDirs();
              void message.success('已恢复默认常用目录');
            }}
          >
            <Button>恢复默认</Button>
          </Popconfirm>,
          <Button key="close" type="primary" onClick={onClose}>
            关闭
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
            label="目录名称"
            rules={[
              { required: true, whitespace: true, message: '请输入目录名称' },
            ]}
          >
            <Input maxLength={64} placeholder="例如：网站目录" />
          </Form.Item>
          <Form.Item
            name="path"
            label="目录路径"
            rules={[
              { required: true, whitespace: true, message: '请输入目录路径' },
              {
                validator: (_, value: string) =>
                  !value || value.trim().startsWith('/')
                    ? Promise.resolve()
                    : Promise.reject(new Error('请输入以 / 开头的绝对路径')),
              },
            ]}
          >
            <Input
              placeholder="例如：/www/wwwroot"
              addonAfter={
                <Button
                  type="text"
                  size="small"
                  icon={<FolderOpen size={15} strokeWidth={1.85} />}
                  aria-label="选择目录"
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
              添加常用目录
            </Button>
          </Form.Item>
        </Form>

        <Table<FavoriteDir>
          size="small"
          rowKey="path"
          dataSource={dirs}
          pagination={false}
          scroll={{ y: 300 }}
          locale={{ emptyText: '暂无常用目录，请在上方添加' }}
          columns={[
            {
              title: '名称',
              dataIndex: 'name',
              width: 160,
              ellipsis: true,
              render: (name: string) => (
                <Typography.Text strong>{name}</Typography.Text>
              ),
            },
            {
              title: '路径',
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
              title: '操作',
              width: 132,
              align: 'right',
              render: (_, row, index) => (
                <Space size={2}>
                  <Tooltip title="上移">
                    <Button
                      type="text"
                      size="small"
                      aria-label="上移"
                      disabled={index === 0}
                      icon={<ArrowUp size={14} />}
                      onClick={() => moveDir(index, -1)}
                    />
                  </Tooltip>
                  <Tooltip title="下移">
                    <Button
                      type="text"
                      size="small"
                      aria-label="下移"
                      disabled={index === dirs.length - 1}
                      icon={<ArrowDown size={14} />}
                      onClick={() => moveDir(index, 1)}
                    />
                  </Tooltip>
                  <Tooltip title="删除">
                    <Button
                      type="text"
                      size="small"
                      danger
                      aria-label="删除"
                      icon={<Trash2 size={14} />}
                      onClick={() => {
                        removeDir(row.path);
                        void message.success(`已移除「${row.name}」`);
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
