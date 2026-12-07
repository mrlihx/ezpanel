import { translator } from "../i18n";
import { useEffect, useState } from "react";
import { Alert, Button, Card, Input, Modal, Popconfirm, Space, Table, Tag, Typography } from "antd";
import type { PanelSDK } from "../panel-sdk";
import { formatAPIError, formatBytes, postJSON } from "../api";

interface FileEntry {
  name: string;
  mode: string;
  size: number;
  modifiedAt: string;
  directory: boolean;
  link: boolean;
}

interface FilePage {
  entries: FileEntry[];
  nextOffset: number;
  more: boolean;
}

interface StreamPreview {
  path: string;
  bytes: number;
  sha256: string;
  isUtf8: boolean;
  textPreview: string;
  hexHead: string;
}

function joinPath(dir: string, name: string): string {
  const clean = dir.endsWith("/") ? dir.slice(0, -1) : dir;
  return `${clean}/${name}`;
}

/**
 * 文件与存储视图：
 * 演示受控文件系统 API（FSList / FSStat / FSHash / FSRead / FSWrite / FSMkdir / FSDelete / FSOpen / FSUpload），
 * 以及文件管理右键/批量菜单上下文（sdk.context.filePaths）。
 * 注意：sdk.pickFile/pickDirectory 仅方便选择路径，不会扩大后端 manifest.fsRoots（/tmp）的授权范围。
 */
export default function FilesView({ sdk }: { sdk: PanelSDK }) {
  const t = translator(sdk.language);
  const [currentDir, setCurrentDir] = useState("/tmp");
  const [page, setPage] = useState<FilePage>({ entries: [], nextOffset: 0, more: false });
  const [offset, setOffset] = useState(0);
  const [error, setError] = useState("");
  const [refreshSeq, setRefreshSeq] = useState(0);

  const [newDirName, setNewDirName] = useState("ezpanel-demo");
  const [targetFile, setTargetFile] = useState("/tmp/ezpanel-demo.txt");
  const [fileText, setFileText] = useState("Hello from ezpanel-demo-plugin!\n");
  const [fileMode, setFileMode] = useState("0600");
  const [binaryPath, setBinaryPath] = useState("/tmp/ezpanel-demo.bin");
  const [preview, setPreview] = useState<StreamPreview>();
  const [statInfo, setStatInfo] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    void sdk
      .api<FilePage>(`/fs/list?path=${encodeURIComponent(currentDir)}&offset=${offset}`, {
        signal: controller.signal,
      })
      .then((res) => setPage(res))
      .catch((err) => {
        if (!controller.signal.aborted) setError(formatAPIError(err, t));
      });
    return () => controller.abort();
  }, [sdk, t, currentDir, offset, refreshSeq]);

  const inspectFile = async (path: string) => {
    try {
      const [meta, hash] = await Promise.all([
        sdk.api<FileEntry>(`/fs/stat?path=${encodeURIComponent(path)}`),
        sdk.api<{ sha256: string }>(`/fs/hash?path=${encodeURIComponent(path)}`).catch(() => ({
          sha256: "-",
        })),
      ]);
      setStatInfo(`${path} · ${meta.mode} · ${formatBytes(meta.size)} · SHA256=${hash.sha256}`);
      if (!meta.directory) {
        const res = await sdk.api<StreamPreview>(`/fs/stream-preview?path=${encodeURIComponent(path)}`);
        setPreview(res);
      }
    } catch (err) {
      sdk.message.error(formatAPIError(err, t));
    }
  };

  const readTextFile = async (path: string) => {
    try {
      const res = await sdk.api<{ path: string; content: string }>(
        `/fs/read?path=${encodeURIComponent(path)}`,
      );
      setTargetFile(res.path);
      setFileText(res.content);
      sdk.message.success(t(`已读取 ${res.path}`, `Read ${res.path}`));
    } catch (err) {
      sdk.message.error(formatAPIError(err, t));
    }
  };

  const uploadBinarySample = async (file?: File) => {
    try {
      const body =
        file ?? new Blob(["\x00\x01\x02EzPanel-Binary-Stream\n"], { type: "application/octet-stream" });
      await sdk.api(`/fs/upload?path=${encodeURIComponent(binaryPath)}`, {
        method: "POST",
        body,
      });
      sdk.message.success(t(`已流式上传到 ${binaryPath}`, `Streamed upload to ${binaryPath}`));
      setRefreshSeq((n) => n + 1);
    } catch (err) {
      sdk.message.error(formatAPIError(err, t));
    }
  };

  return (
    <Space direction="vertical" size="middle" style={{ width: "100%" }}>
      {error && <Alert type="error" showIcon message={error} />}

      {sdk.context?.filePaths?.length ? (
        <Card
          size="small"
          title={t(
            `来自文件菜单的多选路径 (${sdk.context.filePaths.length})`,
            `Paths selected from the file menu (${sdk.context.filePaths.length})`,
          )}
        >
          <Space direction="vertical" style={{ width: "100%" }}>
            {sdk.context.filePaths.map((p) => (
              <Space key={p} wrap>
                <Tag color="cyan">{p}</Tag>
                <Button size="small" onClick={() => void inspectFile(p)}>
                  {t("检查 Stat/Hash/流预览", "Inspect metadata, hash, and stream")}
                </Button>
              </Space>
            ))}
          </Space>
        </Card>
      ) : null}

      <Card
        size="small"
        title={t("授权根目录浏览器（fsRoots: /tmp）", "Authorized directory browser (fsRoots: /tmp)")}
        extra={
          <Space>
            {sdk.pickDirectory && (
              <Button
                size="small"
                onClick={() =>
                  void sdk.pickDirectory?.(currentDir).then((picked) => {
                    if (picked) {
                      setCurrentDir(picked);
                      setOffset(0);
                    }
                  })
                }
              >
                {t("用面板选目录", "Open directory picker")}
              </Button>
            )}
            <Button size="small" onClick={() => setRefreshSeq((n) => n + 1)}>
              {t("刷新", "Refresh")}
            </Button>
          </Space>
        }
      >
        <Space direction="vertical" size="middle" style={{ width: "100%" }}>
          <Space wrap>
            <Input
              style={{ width: 300 }}
              value={currentDir}
              onChange={(e) => {
                setCurrentDir(e.target.value);
                setOffset(0);
              }}
              addonBefore={t("目录", "Directory")}
            />
            <Input
              style={{ width: 200 }}
              value={newDirName}
              onChange={(e) => setNewDirName(e.target.value)}
              placeholder={t("新建子目录名", "New subdirectory name")}
            />
            <Button
              onClick={() =>
                void postJSON(sdk, "/fs/mkdir", { path: joinPath(currentDir, newDirName) })
                  .then(() => {
                    sdk.message.success(t("目录已创建", "Directory created"));
                    setRefreshSeq((n) => n + 1);
                  })
                  .catch((e) => sdk.message.error(formatAPIError(e, t)))
              }
            >
              FSMkdir
            </Button>
          </Space>

          {statInfo && <Alert type="info" showIcon message={statInfo} />}

          <Table
            size="small"
            rowKey="name"
            pagination={false}
            scroll={{ x: "max-content" }}
            dataSource={page.entries}
            columns={[
              {
                title: t("名称", "Name"),
                dataIndex: "name",
                render: (name: string, row) =>
                  row.directory ? (
                    <Button
                      type="link"
                      size="small"
                      style={{ padding: 0 }}
                      onClick={() => {
                        setCurrentDir(joinPath(currentDir, name));
                        setOffset(0);
                      }}
                    >
                      📁 {name}
                    </Button>
                  ) : (
                    <span>{name}</span>
                  ),
              },
              { title: t("权限", "Permissions"), dataIndex: "mode", width: 120 },
              {
                title: t("大小", "Size"),
                dataIndex: "size",
                width: 100,
                render: (v: number, row) => (row.directory ? "-" : formatBytes(v)),
              },
              {
                title: t("操作", "Actions"),
                width: 280,
                render: (_, row) => {
                  const full = joinPath(currentDir, row.name);
                  return (
                    <Space size={4}>
                      <Button size="small" onClick={() => void inspectFile(full)}>
                        Stat/Hash
                      </Button>
                      {!row.directory && (
                        <Button size="small" onClick={() => void readTextFile(full)}>
                          FSRead
                        </Button>
                      )}
                      <Popconfirm
                        title={t(`删除 ${full}？`, `Delete ${full}?`)}
                        onConfirm={() =>
                          void postJSON(sdk, "/fs/delete", { path: full })
                            .then(() => {
                              sdk.message.success(t("已删除", "Deleted"));
                              setRefreshSeq((n) => n + 1);
                            })
                            .catch((e) => sdk.message.error(formatAPIError(e, t)))
                        }
                      >
                        <Button size="small" danger>
                          {t("删除", "Delete")}
                        </Button>
                      </Popconfirm>
                    </Space>
                  );
                },
              },
            ]}
          />

          <Space>
            <Button
              size="small"
              disabled={offset === 0}
              onClick={() => setOffset((v) => Math.max(0, v - 200))}
            >
              {t("上一页", "Previous")}
            </Button>
            <Button size="small" disabled={!page.more} onClick={() => setOffset(page.nextOffset)}>
              {t("下一页", "Next")}
            </Button>
          </Space>
        </Space>
      </Card>

      <div className="cs-grid">
        <Card
          size="small"
          title={t(
            "文本读写（Host.FSRead / FSWrite，限 UTF-8 / 2MiB）",
            "Read and write text (Host.FSRead / FSWrite, UTF-8 up to 2 MiB)",
          )}
        >
          <Space direction="vertical" style={{ width: "100%" }}>
            <Space wrap>
              <Input
                style={{ width: 260 }}
                value={targetFile}
                onChange={(e) => setTargetFile(e.target.value)}
                addonBefore={t("路径", "Path")}
              />
              <Input
                style={{ width: 110 }}
                value={fileMode}
                onChange={(e) => setFileMode(e.target.value)}
                addonBefore="mode"
              />
            </Space>
            <Input.TextArea rows={4} value={fileText} onChange={(e) => setFileText(e.target.value)} />
            <Space>
              <Button onClick={() => void readTextFile(targetFile)}>{t("读取", "Read")}</Button>
              <Button
                type="primary"
                onClick={() =>
                  void postJSON(sdk, "/fs/write", {
                    path: targetFile,
                    content: fileText,
                    mode: fileMode,
                  })
                    .then(() => {
                      sdk.message.success(t("写入成功", "File saved"));
                      setRefreshSeq((n) => n + 1);
                    })
                    .catch((e) => sdk.message.error(formatAPIError(e, t)))
                }
              >
                {t("原子写入", "Write atomically")}
              </Button>
            </Space>
          </Space>
        </Card>

        <Card
          size="small"
          title={t("二进制流传输（Host.FSOpen / FSUpload）", "Binary streaming (Host.FSOpen / FSUpload)")}
        >
          <Space direction="vertical" style={{ width: "100%" }}>
            <Input
              value={binaryPath}
              onChange={(e) => setBinaryPath(e.target.value)}
              addonBefore={t("目标路径", "Destination path")}
            />
            <Space wrap>
              <Button type="primary" onClick={() => void uploadBinarySample()}>
                {t("上传二进制测试样本", "Upload a binary sample")}
              </Button>
              <label>
                <input
                  type="file"
                  style={{ display: "none" }}
                  onChange={(e) => {
                    const f = e.target.files?.[0];
                    if (f) void uploadBinarySample(f);
                    e.target.value = "";
                  }}
                />
                <Typography.Text underline style={{ cursor: "pointer" }}>
                  {t("选择本地文件流式上传", "Select a local file to stream")}
                </Typography.Text>
              </label>
              <Button onClick={() => void inspectFile(binaryPath)}>
                {t("FSOpen 流预览", "Preview file stream")}
              </Button>
            </Space>
            <Typography.Text className="cs-muted">
              {t(
                "选择面板文件不会扩大后端 fsRoots；所有读写均受 Host 路径策略约束。",
                "All file operations, including those from the panel file picker, remain subject to fsRoots.",
              )}
            </Typography.Text>
          </Space>
        </Card>
      </div>

      <Modal
        open={Boolean(preview)}
        title={
          preview ? t(`FSOpen 流式预览 · ${preview.path}`, `FSOpen stream preview · ${preview.path}`) : ""
        }
        onCancel={() => setPreview(undefined)}
        footer={
          <Button type="primary" onClick={() => setPreview(undefined)}>
            {t("关闭", "Close")}
          </Button>
        }
        width={720}
      >
        {preview && (
          <div data-panel-plugin="ezpanel-demo-plugin">
            <Space direction="vertical" style={{ width: "100%" }}>
              <Typography.Text>
                {t("大小：", "Size:")}
                {formatBytes(preview.bytes)} · UTF-8：{String(preview.isUtf8)} · SHA-256：
                <Typography.Text code>{preview.sha256}</Typography.Text>
              </Typography.Text>
              <pre
                className="cs-pre cs-modal-pre"
                style={{
                  whiteSpace: "pre-wrap",
                  overflowWrap: "anywhere",
                  wordBreak: "break-word",
                  overflow: "auto",
                  maxHeight: "60vh",
                  maxWidth: "100%",
                }}
              >
                {preview.isUtf8
                  ? preview.textPreview
                  : t(`HEX 前 64 字节: ${preview.hexHead}`, `First 64 bytes in hex: ${preview.hexHead}`)}
              </pre>
            </Space>
          </div>
        )}
      </Modal>
    </Space>
  );
}
