import { useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Form,
  Input,
  Modal,
  Segmented,
  Space,
  Tag,
  Typography,
} from 'antd';
import { FolderOpen } from 'lucide-react';
import { diffFiles, type DiffLine, type FileDiffResult } from '../../api/file';
import { MONO_FONT } from '../../styles/tokens';
import FilePicker from './FilePicker';

function parentDir(path?: string, fallback = '/') {
  const trimmed = path?.trim();
  if (!trimmed || !trimmed.startsWith('/')) return fallback;
  const idx = trimmed.lastIndexOf('/');
  return idx > 0 ? trimmed.slice(0, idx) : '/';
}

export default function FileDiffModal({
  open,
  currentDir = '/',
  initialPathA,
  initialPathB,
  onClose,
}: {
  open: boolean;
  currentDir?: string;
  initialPathA?: string;
  initialPathB?: string;
  onClose: () => void;
}) {
  const [form] = Form.useForm<{ pathA: string; pathB: string }>();
  const [viewMode, setViewMode] = useState<'unified' | 'split'>('unified');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [result, setResult] = useState<FileDiffResult | null>(null);
  const [picking, setPicking] = useState<'pathA' | 'pathB' | null>(null);

  const runDiff = async (pathA: string, pathB: string) => {
    if (!pathA || !pathB) return;
    setLoading(true);
    setError('');
    try {
      const data = await diffFiles(pathA, pathB);
      setResult(data);
    } catch (e) {
      setResult(null);
      setError(e instanceof Error ? e.message : '文件对比失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    form.setFieldsValue({
      pathA: initialPathA ?? '',
      pathB: initialPathB ?? '',
    });
    void Promise.resolve().then(() => {
      if (cancelled) return;
      setResult(null);
      setError('');
      if (initialPathA && initialPathB) {
        void runDiff(initialPathA, initialPathB);
      }
    });
    return () => {
      cancelled = true;
    };
  }, [open, initialPathA, initialPathB, form]);

  const buildSplitRows = (lines: DiffLine[]) => {
    const rows: { left?: DiffLine; right?: DiffLine }[] = [];
    let i = 0;
    while (i < lines.length) {
      const cur = lines[i];
      if (cur.type === 'equal') {
        rows.push({ left: cur, right: cur });
        i++;
      } else {
        const dels: DiffLine[] = [];
        const adds: DiffLine[] = [];
        while (i < lines.length && lines[i].type === 'del') {
          dels.push(lines[i++]);
        }
        while (i < lines.length && lines[i].type === 'add') {
          adds.push(lines[i++]);
        }
        const maxLen = Math.max(dels.length, adds.length);
        for (let k = 0; k < maxLen; k++) {
          rows.push({ left: dels[k], right: adds[k] });
        }
      }
    }
    return rows;
  };

  return (
    <>
      <Modal
        open={open}
        title="文本文件对比"
        width={780}
        onCancel={onClose}
        footer={[
          <Button key="close" type="primary" onClick={onClose}>
            关闭
          </Button>,
        ]}
      >
        <Form
          form={form}
          layout="horizontal"
          labelCol={{ span: 5 }}
          wrapperCol={{ span: 19 }}
          colon={false}
          onFinish={(values) =>
            void runDiff(values.pathA.trim(), values.pathB.trim())
          }
          style={{ marginBottom: 12 }}
        >
          <Form.Item label="左侧文件 (A)" required style={{ marginBottom: 8 }}>
            <Space.Compact style={{ width: '100%' }}>
              <Form.Item
                name="pathA"
                noStyle
                rules={[{ required: true, message: '请选择左侧文件' }]}
              >
                <Input placeholder="请选择或输入左侧文件绝对路径" />
              </Form.Item>
              <Button
                icon={<FolderOpen size={14} />}
                onClick={() => setPicking('pathA')}
              >
                选择文件
              </Button>
            </Space.Compact>
          </Form.Item>
          <Form.Item label="右侧文件 (B)" required style={{ marginBottom: 8 }}>
            <Space.Compact style={{ width: '100%' }}>
              <Form.Item
                name="pathB"
                noStyle
                rules={[{ required: true, message: '请选择右侧文件' }]}
              >
                <Input placeholder="请选择或输入右侧文件绝对路径" />
              </Form.Item>
              <Button
                icon={<FolderOpen size={14} />}
                onClick={() => setPicking('pathB')}
              >
                选择文件
              </Button>
            </Space.Compact>
          </Form.Item>
          <Form.Item
            wrapperCol={{ offset: 5, span: 19 }}
            style={{ marginBottom: 0 }}
          >
            <Space wrap>
              <Button type="primary" htmlType="submit" loading={loading}>
                开始对比
              </Button>
              <Segmented
                size="small"
                value={viewMode}
                onChange={(v) => setViewMode(v as 'unified' | 'split')}
                options={[
                  { label: '统一视图', value: 'unified' },
                  { label: '并排对比', value: 'split' },
                ]}
              />
              {result && (
                <Space size={6}>
                  <Tag color="green">+{result.added} 新增</Tag>
                  <Tag color="red">-{result.removed} 删除</Tag>
                </Space>
              )}
            </Space>
          </Form.Item>
        </Form>

        {error && (
          <Alert
            type="error"
            showIcon
            message={error}
            style={{ marginBottom: 12 }}
          />
        )}

        {result && (
          <div
            style={{
              border: '1px solid rgba(128,128,128,0.25)',
              borderRadius: 6,
              overflow: 'auto',
              maxHeight: '55vh',
              fontFamily: MONO_FONT,
              fontSize: 12.5,
              lineHeight: 1.55,
            }}
          >
            {result.lines.length === 0 ? (
              <div style={{ padding: 16 }}>
                <Typography.Text type="secondary">
                  两个文件内容均为空
                </Typography.Text>
              </div>
            ) : viewMode === 'unified' ? (
              <table style={{ width: '100%', borderCollapse: 'collapse' }}>
                <tbody>
                  {result.lines.map((line, idx) => {
                    const bg =
                      line.type === 'add'
                        ? 'rgba(82, 196, 26, 0.16)'
                        : line.type === 'del'
                          ? 'rgba(255, 77, 79, 0.16)'
                          : 'transparent';
                    const prefix =
                      line.type === 'add'
                        ? '+'
                        : line.type === 'del'
                          ? '-'
                          : ' ';
                    return (
                      <tr key={idx} style={{ background: bg }}>
                        <td
                          style={{
                            width: 44,
                            textAlign: 'right',
                            padding: '0 6px',
                            opacity: 0.55,
                            userSelect: 'none',
                          }}
                        >
                          {line.lineA ?? ''}
                        </td>
                        <td
                          style={{
                            width: 44,
                            textAlign: 'right',
                            padding: '0 6px',
                            opacity: 0.55,
                            userSelect: 'none',
                            borderRight: '1px solid rgba(128,128,128,0.2)',
                          }}
                        >
                          {line.lineB ?? ''}
                        </td>
                        <td
                          style={{
                            width: 18,
                            textAlign: 'center',
                            fontWeight: 600,
                            color:
                              line.type === 'add'
                                ? '#389e0d'
                                : line.type === 'del'
                                  ? '#cf1322'
                                  : undefined,
                            userSelect: 'none',
                          }}
                        >
                          {prefix}
                        </td>
                        <td
                          style={{
                            whiteSpace: 'pre',
                            padding: '0 8px',
                          }}
                        >
                          {line.text}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            ) : (
              <table style={{ width: '100%', borderCollapse: 'collapse' }}>
                <thead>
                  <tr style={{ background: 'rgba(128,128,128,0.08)' }}>
                    <th
                      colSpan={2}
                      style={{
                        textAlign: 'left',
                        padding: '4px 8px',
                        borderBottom: '1px solid rgba(128,128,128,0.2)',
                        borderRight: '1px solid rgba(128,128,128,0.2)',
                      }}
                    >
                      {result.nameA}
                    </th>
                    <th
                      colSpan={2}
                      style={{
                        textAlign: 'left',
                        padding: '4px 8px',
                        borderBottom: '1px solid rgba(128,128,128,0.2)',
                      }}
                    >
                      {result.nameB}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {buildSplitRows(result.lines).map((row, idx) => (
                    <tr key={idx}>
                      <td
                        style={{
                          width: 40,
                          textAlign: 'right',
                          padding: '0 6px',
                          opacity: 0.55,
                          background:
                            row.left?.type === 'del'
                              ? 'rgba(255, 77, 79, 0.16)'
                              : 'transparent',
                        }}
                      >
                        {row.left?.lineA ?? ''}
                      </td>
                      <td
                        style={{
                          width: '50%',
                          whiteSpace: 'pre-wrap',
                          wordBreak: 'break-all',
                          padding: '0 8px',
                          borderRight: '1px solid rgba(128,128,128,0.2)',
                          background:
                            row.left?.type === 'del'
                              ? 'rgba(255, 77, 79, 0.16)'
                              : 'transparent',
                        }}
                      >
                        {row.left?.text ?? ''}
                      </td>
                      <td
                        style={{
                          width: 40,
                          textAlign: 'right',
                          padding: '0 6px',
                          opacity: 0.55,
                          background:
                            row.right?.type === 'add'
                              ? 'rgba(82, 196, 26, 0.16)'
                              : 'transparent',
                        }}
                      >
                        {row.right?.lineB ?? ''}
                      </td>
                      <td
                        style={{
                          width: '50%',
                          whiteSpace: 'pre-wrap',
                          wordBreak: 'break-all',
                          padding: '0 8px',
                          background:
                            row.right?.type === 'add'
                              ? 'rgba(82, 196, 26, 0.16)'
                              : 'transparent',
                        }}
                      >
                        {row.right?.text ?? ''}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>
        )}
      </Modal>
      {picking && (
        <FilePicker
          title={picking === 'pathA' ? '选择左侧文件 (A)' : '选择右侧文件 (B)'}
          initialPath={parentDir(form.getFieldValue(picking), currentDir)}
          onSelect={(selectedPath) => {
            form.setFieldValue(picking, selectedPath);
            setPicking(null);
          }}
          onClose={() => setPicking(null)}
        />
      )}
    </>
  );
}
