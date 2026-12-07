import { translator } from "../i18n";
import { useEffect, useState } from "react";
import {
  Alert,
  Button,
  Card,
  Descriptions,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
} from "antd";
import type { PanelSDK } from "../panel-sdk";
import { formatAPIError, formatBytes, postJSON } from "../api";

interface ResourceRow {
  id: string;
  name: string;
  kind?: string;
  status?: string;
  version?: string;
  domains?: string[];
  expiresAt?: string;
  latestBackup?: { createdAt?: string; kind?: string };
}

interface SiteDetail {
  id: string;
  name: string;
  projectType: string;
  enabled: boolean;
  runtimeVersion: string;
  runtimePort: number;
  proxyRoutes?: Array<{ name: string; path: string; enabled: boolean }>;
}

interface SiteBackupRow {
  id: string;
  fileName: string;
  storageType: string;
  size: number;
  createdAt: string;
}

interface DBBackupRow {
  id: string;
  database: string;
  fileName: string;
  size: number;
  createdAt: string;
}

interface LogModalQuery {
  kind: "site" | "container";
  id: string;
  name: string;
  logType: "access" | "error";
  lines: number;
  keyword: string;
}

const RUNTIME_PROJECT_TYPES = new Set(["nodejs", "python", "go"]);

/**
 * 资源与运维视图：
 * 完整展示网站、Docker 容器、数据库、SSL 证书、Compose 编排与系统应用六大资源接口；
 * 自动响应 sdk.context.siteId（网站设置内嵌页）与 sdk.context.resource（资源列表操作菜单），
 * 并按面板真实业务能力约束操作按钮（例如仅 Node.js/Python/Go 项目支持重启，MySQL/MariaDB 支持库备份）。
 */
export default function ResourcesView({ sdk }: { sdk: PanelSDK }) {
  const t = translator(sdk.language);
  const ctxKind = sdk.context?.resource?.kind;
  const ctxResourceId = sdk.context?.resource?.id;
  const [subTab, setSubTab] = useState<string>(ctxKind || "sites");
  const [sites, setSites] = useState<ResourceRow[]>([]);
  const [containers, setContainers] = useState<ResourceRow[]>([]);
  const [databases, setDatabases] = useState<ResourceRow[]>([]);
  const [certificates, setCertificates] = useState<ResourceRow[]>([]);
  const [composeList, setComposeList] = useState<ResourceRow[]>([]);
  const [apps, setApps] = useState<ResourceRow[]>([]);
  const [tabErrors, setTabErrors] = useState<Record<string, string>>({});
  const [refreshSeq, setRefreshSeq] = useState(0);

  // 日志与 JSON 采样弹窗状态
  const [outputOpen, setOutputOpen] = useState(false);
  const [outputTitle, setOutputTitle] = useState("");
  const [outputContent, setOutputContent] = useState("");
  const [logQuery, setLogQuery] = useState<LogModalQuery | null>(null);
  const [wrapLog, setWrapLog] = useState(true);
  const [logLoading, setLogLoading] = useState(false);

  // 站点详情与备份
  const [selectedSite, setSelectedSite] = useState<SiteDetail>();
  const [siteBackups, setSiteBackups] = useState<SiteBackupRow[]>([]);
  const [activeSiteId, setActiveSiteId] = useState<string>(sdk.context?.siteId || "");

  // 数据库操作状态
  const [selectedDBId, setSelectedDBId] = useState("");
  const [dbNames, setDbNames] = useState<string[]>([]);
  const [dbBackupName, setDbBackupName] = useState("");
  const [dbBackups, setDbBackups] = useState<DBBackupRow[]>([]);
  const [dbDetailError, setDbDetailError] = useState("");

  // 证书绑定
  const [bindSiteId, setBindSiteId] = useState("");
  const [bindCertId, setBindCertId] = useState("");
  const [forceHTTPS, setForceHTTPS] = useState(false);

  useEffect(() => {
    if (ctxKind) setSubTab(ctxKind);
  }, [ctxKind]);

  useEffect(() => {
    if (sdk.context?.siteId) setActiveSiteId(sdk.context.siteId);
  }, [sdk.context?.siteId]);

  useEffect(() => {
    const controller = new AbortController();
    const nextErrors: Record<string, string> = {};
    const loadKind = async (key: string, path: string): Promise<ResourceRow[]> => {
      try {
        return await sdk.api<ResourceRow[]>(path, { signal: controller.signal });
      } catch (err) {
        if (!controller.signal.aborted) {
          nextErrors[key] = formatAPIError(err, t);
        }
        return [];
      }
    };

    void Promise.all([
      loadKind("sites", "/resources/sites"),
      loadKind("containers", "/resources/containers"),
      loadKind("databases", "/resources/databases"),
      loadKind("certificates", "/resources/certificates"),
      loadKind("compose", "/resources/compose"),
      loadKind("apps", "/resources/apps"),
    ]).then(([s, c, d, cert, comp, appRows]) => {
      if (controller.signal.aborted) return;
      setSites(s);
      setContainers(c);
      setDatabases(d);
      setCertificates(cert);
      setComposeList(comp);
      setApps(appRows);
      setTabErrors(nextErrors);
    });
    return () => controller.abort();
  }, [sdk, t, refreshSeq]);

  useEffect(() => {
    if (!activeSiteId) return;
    const controller = new AbortController();
    void Promise.all([
      sdk.api<SiteDetail>(`/resources/site-detail?id=${encodeURIComponent(activeSiteId)}`, {
        signal: controller.signal,
      }),
      sdk.api<{ list: SiteBackupRow[] }>(
        `/resources/site-backups?id=${encodeURIComponent(activeSiteId)}&page=1&size=10`,
        { signal: controller.signal },
      ),
    ])
      .then(([detail, page]) => {
        setSelectedSite(detail);
        setSiteBackups(page.list || []);
      })
      .catch((err) => {
        if (!controller.signal.aborted) sdk.message.warning(formatAPIError(err, t));
      });
    return () => controller.abort();
  }, [sdk, t, activeSiteId, refreshSeq]);

  const handleTask = (res: { taskId: string }, label: string) => {
    sdk.message.success(t(`${label}已提交任务：${res.taskId}`, `${label} task submitted: ${res.taskId}`));
    sdk.showTask?.(res.taskId);
  };

  const fetchLogs = async (query: LogModalQuery) => {
    setLogLoading(true);
    try {
      const path =
        query.kind === "site"
          ? `/resources/site-logs?id=${encodeURIComponent(query.id)}&type=${encodeURIComponent(query.logType)}&lines=${query.lines}&keyword=${encodeURIComponent(query.keyword)}`
          : `/resources/container-logs?id=${encodeURIComponent(query.id)}&lines=${query.lines}`;
      const res = await sdk.api<{ content: string; truncated?: boolean }>(path);
      setLogQuery(query);
      setOutputTitle(
        query.kind === "site"
          ? t(`网站日志 · ${query.name}`, `Site logs · ${query.name}`)
          : t(`容器日志 · ${query.name}`, `Container logs · ${query.name}`),
      );
      setOutputContent(res.content || t("（暂无日志输出）", "No log output yet"));
      setOutputOpen(true);
    } catch (err) {
      sdk.message.error(formatAPIError(err, t));
    } finally {
      setLogLoading(false);
    }
  };

  const openOutput = (title: string, content: string) => {
    setLogQuery(null);
    setOutputTitle(title);
    setOutputContent(content);
    setOutputOpen(true);
  };

  const confirmSiteRestore = (siteId: string, backupId: string, siteName: string) => {
    let typed = "";
    sdk.modal.confirm({
      title: t("确认恢复网站备份", "Confirm site backup restore"),
      content: (
        <Space direction="vertical" style={{ width: "100%" }}>
          <Typography.Text>
            {t("请输入站点名称", "Enter the site name")} <Typography.Text code>{siteName}</Typography.Text>{" "}
            {t("确认恢复（目标站点需已停止）。", "to confirm. Stop the target site before restoring.")}
          </Typography.Text>
          <Input onChange={(e) => (typed = e.target.value)} placeholder={siteName} />
        </Space>
      ),
      onOk: async () => {
        try {
          const res = await postJSON<{ taskId: string }>(sdk, "/resources/site-backup-restore", {
            siteId,
            backupId,
            confirmName: typed,
          });
          handleTask(res, t("站点恢复", "Site restore"));
        } catch (err) {
          sdk.message.error(formatAPIError(err, t));
        }
      },
    });
  };

  const loadDatabaseDetails = async (serverId: string) => {
    setSelectedDBId(serverId);
    setDbDetailError("");
    const errors: string[] = [];
    const [names, page] = await Promise.all([
      sdk.api<string[]>(`/resources/database-names?id=${encodeURIComponent(serverId)}`).catch((err) => {
        errors.push(t("可备份库列表：", "Databases available for backup: ") + formatAPIError(err, t));
        return [] as string[];
      }),
      sdk
        .api<{ list: DBBackupRow[] }>(
          `/resources/database-backups?id=${encodeURIComponent(serverId)}&page=1&size=10`,
        )
        .catch((err) => {
          errors.push(t("备份历史：", "Backup history: ") + formatAPIError(err, t));
          return { list: [] as DBBackupRow[] };
        }),
    ]);
    setDbNames(names || []);
    setDbBackupName(names?.[0] || "");
    setDbBackups(page.list || []);
    if (errors.length) setDbDetailError(errors.join(t("；", "; ")));
  };

  const confirmDBRestore = (serverId: string, backupId: string, dbName: string) => {
    let typed = "";
    sdk.modal.confirm({
      title: t("确认恢复数据库备份", "Confirm database backup restore"),
      content: (
        <Space direction="vertical" style={{ width: "100%" }}>
          <Typography.Text>
            {t("请输入原库名", "Enter the original database name")}{" "}
            <Typography.Text code>{dbName}</Typography.Text> {t("进行精确确认：", "to confirm:")}
          </Typography.Text>
          <Input onChange={(e) => (typed = e.target.value)} placeholder={dbName} />
        </Space>
      ),
      onOk: async () => {
        try {
          const res = await postJSON<{ taskId: string }>(sdk, "/resources/database-restore", {
            serverId,
            backupId,
            confirmDatabase: typed,
          });
          handleTask(res, t("数据库恢复", "Database restore"));
        } catch (err) {
          sdk.message.error(formatAPIError(err, t));
        }
      },
    });
  };

  const controlContainer = (id: string, action: "start" | "stop" | "restart") =>
    void postJSON<{ taskId: string }>(sdk, "/resources/container-control", { id, action })
      .then((r) => handleTask(r, t(`容器 ${action}`, `Container ${action}`)))
      .catch((e) => sdk.message.error(formatAPIError(e, t)));

  const controlApp = (id: string, action: "start" | "stop" | "restart" | "reload") =>
    void postJSON<{ taskId: string }>(sdk, "/resources/app-control", { id, action })
      .then((r) => handleTask(r, t(`应用 ${action}`, `Application ${action}`)))
      .catch((e) => sdk.message.error(formatAPIError(e, t)));

  const highlightClass = (kind: string, id: string) =>
    (ctxKind === kind && ctxResourceId === id) || (kind === "sites" && activeSiteId === id)
      ? "cs-row-highlight"
      : "";

  return (
    <Space direction="vertical" size="middle" style={{ width: "100%" }}>
      {tabErrors[subTab] && <Alert type="warning" showIcon message={tabErrors[subTab]} />}

      {sdk.context?.resource && (
        <Alert
          type="info"
          showIcon
          message={t(
            `来自资源菜单上下文：${sdk.context.resource.kind} · ${sdk.context.resource.name || sdk.context.resource.id}${sdk.context.resource.engine ? ` (${sdk.context.resource.engine})` : ""}`,
            `Opened from the resource menu: ${sdk.context.resource.kind} · ${sdk.context.resource.name || sdk.context.resource.id}${sdk.context.resource.engine ? ` (${sdk.context.resource.engine})` : ""}`,
          )}
          action={
            <Space>
              {sdk.context.resource.kind === "sites" && (
                <Button size="small" onClick={() => setActiveSiteId(sdk.context!.resource!.id)}>
                  {t("加载站点详情", "Load site details")}
                </Button>
              )}
              {sdk.context.resource.kind === "containers" && (
                <Button
                  size="small"
                  onClick={() =>
                    void fetchLogs({
                      kind: "container",
                      id: sdk.context!.resource!.id,
                      name: sdk.context!.resource!.name || sdk.context!.resource!.id,
                      logType: "access",
                      lines: 100,
                      keyword: "",
                    })
                  }
                >
                  {t("查看容器日志", "View container logs")}
                </Button>
              )}
              {sdk.context.resource.kind === "databases" && (
                <Button size="small" onClick={() => void loadDatabaseDetails(sdk.context!.resource!.id)}>
                  {t("加载库与备份", "Load databases and backups")}
                </Button>
              )}
            </Space>
          }
        />
      )}

      <Tabs
        activeKey={subTab}
        onChange={setSubTab}
        tabBarExtraContent={
          <Button size="small" onClick={() => setRefreshSeq((n) => n + 1)}>
            {t("刷新全部资源", "Refresh all resources")}
          </Button>
        }
        items={[
          {
            key: "sites",
            label: t(`网站 (${sites.length})`, `Sites (${sites.length})`),
            children: (
              <Space direction="vertical" size="middle" style={{ width: "100%" }}>
                <Table
                  size="small"
                  rowKey="id"
                  pagination={{ pageSize: 6 }}
                  scroll={{ x: "max-content" }}
                  rowClassName={(row) => highlightClass("sites", row.id)}
                  dataSource={sites}
                  columns={[
                    { title: t("名称", "Name"), dataIndex: "name" },
                    { title: t("类型", "Type"), dataIndex: "kind", width: 100 },
                    {
                      title: t("状态", "Status"),
                      dataIndex: "status",
                      width: 90,
                      render: (v: string) => <Tag color={v === "enabled" ? "green" : "default"}>{v}</Tag>,
                    },
                    {
                      title: t("域名", "Domains"),
                      dataIndex: "domains",
                      render: (d?: string[]) => d?.join(", ") || "-",
                    },
                    {
                      title: t("操作", "Actions"),
                      width: 340,
                      render: (_, row) => {
                        const canRestart =
                          RUNTIME_PROJECT_TYPES.has(row.kind || "") && row.status === "enabled";
                        const canBackup = row.kind !== "proxy";
                        return (
                          <Space wrap size={4}>
                            <Button size="small" onClick={() => setActiveSiteId(row.id)}>
                              {t("详情/备份", "Details / backups")}
                            </Button>
                            <Button
                              size="small"
                              onClick={() =>
                                void fetchLogs({
                                  kind: "site",
                                  id: row.id,
                                  name: row.name,
                                  logType: "access",
                                  lines: 100,
                                  keyword: "",
                                })
                              }
                            >
                              {t("日志", "Logs")}
                            </Button>
                            {canBackup ? (
                              <Button
                                size="small"
                                onClick={() =>
                                  void postJSON<{ taskId: string }>(sdk, "/resources/site-backup", {
                                    id: row.id,
                                  })
                                    .then((r) => handleTask(r, t("网站备份", "Site backup")))
                                    .catch((e) => sdk.message.error(formatAPIError(e, t)))
                                }
                              >
                                {t("备份", "Back up")}
                              </Button>
                            ) : (
                              <Tooltip
                                title={t(
                                  "纯反代站点无本地项目目录，不支持站点文件备份",
                                  "Reverse-proxy-only sites have no local project directory to back up",
                                )}
                              >
                                <Button size="small" disabled>
                                  {t("备份", "Back up")}
                                </Button>
                              </Tooltip>
                            )}
                            {canRestart ? (
                              <Popconfirm
                                title={t(`确认重启 ${row.name}？`, `Restart ${row.name}?`)}
                                onConfirm={() =>
                                  void postJSON<{ taskId: string }>(sdk, "/resources/site-restart", {
                                    id: row.id,
                                  })
                                    .then((r) => handleTask(r, t("网站重启", "Site restart")))
                                    .catch((e) => sdk.message.error(formatAPIError(e, t)))
                                }
                              >
                                <Button size="small">{t("重启", "Restart")}</Button>
                              </Popconfirm>
                            ) : (
                              <Tooltip
                                title={t(
                                  "仅已启用的 Node.js / Python / Go 项目支持重启；PHP / 静态 / 反代站点请使用启停",
                                  "Only enabled Node.js, Python, and Go projects can be restarted. For PHP, static, and reverse-proxy sites, use enable or disable.",
                                )}
                              >
                                <Button size="small" disabled>
                                  {t("重启", "Restart")}
                                </Button>
                              </Tooltip>
                            )}
                            <Popconfirm
                              title={
                                row.status === "enabled"
                                  ? t(`确认停用 ${row.name}？`, `Disable ${row.name}?`)
                                  : t(`确认启用 ${row.name}？`, `Enable ${row.name}?`)
                              }
                              onConfirm={() =>
                                void postJSON<{ taskId: string }>(sdk, "/resources/site-control", {
                                  id: row.id,
                                  action: row.status === "enabled" ? "stop" : "start",
                                })
                                  .then((r) => handleTask(r, t("网站状态切换", "Site status change")))
                                  .catch((e) => sdk.message.error(formatAPIError(e, t)))
                              }
                            >
                              <Button size="small">
                                {row.status === "enabled" ? t("停用", "Disable") : t("启用", "Enable")}
                              </Button>
                            </Popconfirm>
                          </Space>
                        );
                      },
                    },
                  ]}
                />

                {selectedSite && (
                  <Card
                    size="small"
                    title={t(
                      `站点详情与备份历史 · ${selectedSite.name}`,
                      `Site details and backup history · ${selectedSite.name}`,
                    )}
                  >
                    <Descriptions size="small" column={{ xs: 1, sm: 3 }}>
                      <Descriptions.Item label={t("项目类型", "Project type")}>
                        {selectedSite.projectType}
                      </Descriptions.Item>
                      <Descriptions.Item label={t("运行时", "Runtime")}>
                        {selectedSite.runtimeVersion || "-"} {t("(端口", "(port")}{" "}
                        {selectedSite.runtimePort || "-"})
                      </Descriptions.Item>
                      <Descriptions.Item label={t("反代路由", "Proxy routes")}>
                        {selectedSite.proxyRoutes?.length || 0} {t("条", "routes")}
                      </Descriptions.Item>
                    </Descriptions>
                    <Table
                      size="small"
                      rowKey="id"
                      style={{ marginTop: 12 }}
                      pagination={false}
                      scroll={{ x: "max-content" }}
                      dataSource={siteBackups}
                      columns={[
                        { title: t("归档文件", "Archive"), dataIndex: "fileName" },
                        { title: t("存储", "Storage"), dataIndex: "storageType", width: 90 },
                        {
                          title: t("大小", "Size"),
                          dataIndex: "size",
                          width: 100,
                          render: (v: number) => formatBytes(v),
                        },
                        {
                          title: t("操作", "Actions"),
                          width: 180,
                          render: (_, b) => (
                            <Space size={4}>
                              <Button
                                size="small"
                                onClick={() =>
                                  void postJSON<{ taskId: string }>(sdk, "/resources/site-backup-verify", {
                                    siteId: selectedSite.id,
                                    backupId: b.id,
                                  })
                                    .then((r) => handleTask(r, t("归档校验", "Archive verification")))
                                    .catch((e) => sdk.message.error(formatAPIError(e, t)))
                                }
                              >
                                {t("校验", "Verify")}
                              </Button>
                              <Button
                                size="small"
                                danger
                                onClick={() => confirmSiteRestore(selectedSite.id, b.id, selectedSite.name)}
                              >
                                {t("恢复", "Restore")}
                              </Button>
                            </Space>
                          ),
                        },
                      ]}
                    />
                  </Card>
                )}
              </Space>
            ),
          },
          {
            key: "containers",
            label: t(`容器 (${containers.length})`, `Containers (${containers.length})`),
            children: (
              <Table
                size="small"
                rowKey="id"
                pagination={{ pageSize: 8 }}
                scroll={{ x: "max-content" }}
                rowClassName={(row) => highlightClass("containers", row.id)}
                dataSource={containers}
                columns={[
                  { title: t("名称", "Name"), dataIndex: "name" },
                  { title: t("镜像", "Image"), dataIndex: "kind", ellipsis: true },
                  { title: t("状态", "Status"), dataIndex: "status", width: 120 },
                  {
                    title: t("操作", "Actions"),
                    width: 360,
                    render: (_, row) => (
                      <Space wrap size={4}>
                        <Button
                          size="small"
                          onClick={() =>
                            void fetchLogs({
                              kind: "container",
                              id: row.id,
                              name: row.name,
                              logType: "access",
                              lines: 100,
                              keyword: "",
                            })
                          }
                        >
                          {t("日志", "Logs")}
                        </Button>
                        <Button
                          size="small"
                          onClick={() =>
                            void sdk
                              .api(`/resources/container-stats?id=${encodeURIComponent(row.id)}`)
                              .then((stats) =>
                                openOutput(
                                  t(`容器资源采样 · ${row.name}`, `Container metrics · ${row.name}`),
                                  JSON.stringify(stats, null, 2),
                                ),
                              )
                              .catch((e) => sdk.message.error(formatAPIError(e, t)))
                          }
                        >
                          {t("采样", "Sample")}
                        </Button>
                        <Popconfirm
                          title={t(`启动容器 ${row.name}？`, `Start container ${row.name}?`)}
                          onConfirm={() => controlContainer(row.id, "start")}
                        >
                          <Button size="small">{t("启动", "Start")}</Button>
                        </Popconfirm>
                        <Popconfirm
                          title={t(`停止容器 ${row.name}？`, `Stop container ${row.name}?`)}
                          onConfirm={() => controlContainer(row.id, "stop")}
                        >
                          <Button size="small" danger>
                            {t("停止", "Stop")}
                          </Button>
                        </Popconfirm>
                        <Popconfirm
                          title={t(`重启容器 ${row.name}？`, `Restart container ${row.name}?`)}
                          onConfirm={() => controlContainer(row.id, "restart")}
                        >
                          <Button size="small">{t("重启", "Restart")}</Button>
                        </Popconfirm>
                      </Space>
                    ),
                  },
                ]}
              />
            ),
          },
          {
            key: "databases",
            label: t(`数据库 (${databases.length})`, `Databases (${databases.length})`),
            children: (
              <Space direction="vertical" size="middle" style={{ width: "100%" }}>
                <Table
                  size="small"
                  rowKey="id"
                  pagination={{ pageSize: 6 }}
                  scroll={{ x: "max-content" }}
                  rowClassName={(row) => highlightClass("databases", row.id)}
                  dataSource={databases}
                  columns={[
                    { title: t("名称", "Name"), dataIndex: "name" },
                    { title: t("引擎", "Engine"), dataIndex: "kind", width: 110 },
                    { title: t("状态", "Status"), dataIndex: "status", width: 110 },
                    {
                      title: t("操作", "Actions"),
                      width: 140,
                      render: (_, row) => {
                        const supportsBackup = row.kind === "mysql" || row.kind === "mariadb";
                        return supportsBackup ? (
                          <Button size="small" onClick={() => void loadDatabaseDetails(row.id)}>
                            {t("库与备份", "Databases and backups")}
                          </Button>
                        ) : (
                          <Tooltip
                            title={t(
                              "Host 数据库备份与恢复仅支持 MySQL / MariaDB 实例",
                              "Host database backup and restore support MySQL and MariaDB instances",
                            )}
                          >
                            <Button size="small" disabled>
                              {t("库与备份", "Databases and backups")}
                            </Button>
                          </Tooltip>
                        );
                      },
                    },
                  ]}
                />
                {selectedDBId && (
                  <Card
                    size="small"
                    title={t(`实例管理 · ${selectedDBId}`, `Manage instance · ${selectedDBId}`)}
                  >
                    <Space direction="vertical" style={{ width: "100%" }}>
                      {dbDetailError && <Alert type="warning" showIcon message={dbDetailError} />}
                      <Space wrap>
                        <Select
                          style={{ width: 220 }}
                          value={dbBackupName || undefined}
                          onChange={setDbBackupName}
                          placeholder={t("选择数据库名", "Select a database")}
                          options={dbNames.map((n) => ({ value: n, label: n }))}
                        />
                        <Button
                          type="primary"
                          disabled={!dbBackupName}
                          onClick={() =>
                            void postJSON<{ taskId: string }>(sdk, "/resources/database-backup", {
                              serverId: selectedDBId,
                              name: dbBackupName,
                            })
                              .then((r) => handleTask(r, t("数据库备份", "Database backup")))
                              .catch((e) => sdk.message.error(formatAPIError(e, t)))
                          }
                        >
                          {t("备份选中库", "Back up selected database")}
                        </Button>
                      </Space>
                      <Table
                        size="small"
                        rowKey="id"
                        pagination={false}
                        scroll={{ x: "max-content" }}
                        dataSource={dbBackups}
                        columns={[
                          { title: t("数据库", "Database"), dataIndex: "database" },
                          { title: t("文件名", "Filename"), dataIndex: "fileName" },
                          {
                            title: t("大小", "Size"),
                            dataIndex: "size",
                            render: (v: number) => formatBytes(v),
                          },
                          {
                            title: t("恢复", "Restore"),
                            render: (_, row) => (
                              <Button
                                size="small"
                                danger
                                onClick={() => confirmDBRestore(selectedDBId, row.id, row.database)}
                              >
                                {t("恢复", "Restore")}
                              </Button>
                            ),
                          },
                        ]}
                      />
                    </Space>
                  </Card>
                )}
              </Space>
            ),
          },
          {
            key: "certificates",
            label: t(`证书 (${certificates.length})`, `Certificates (${certificates.length})`),
            children: (
              <Space direction="vertical" size="middle" style={{ width: "100%" }}>
                <Space wrap>
                  <Select
                    style={{ width: 200 }}
                    placeholder={t("选择已授权站点", "Select an authorized site")}
                    value={bindSiteId || undefined}
                    onChange={setBindSiteId}
                    options={sites.map((s) => ({ value: s.id, label: s.name }))}
                  />
                  <Select
                    style={{ width: 240 }}
                    placeholder={t("选择证书", "Select a certificate")}
                    value={bindCertId || undefined}
                    onChange={setBindCertId}
                    options={certificates.map((c) => ({ value: c.id, label: c.name || c.id }))}
                  />
                  <Space size={6}>
                    <Typography.Text className="cs-muted">{t("强制 HTTPS", "Force HTTPS")}</Typography.Text>
                    <Switch checked={forceHTTPS} onChange={setForceHTTPS} />
                  </Space>
                  <Button
                    type="primary"
                    disabled={!bindSiteId || !bindCertId}
                    onClick={() =>
                      void postJSON<{ taskId: string }>(sdk, "/resources/certificate-bind", {
                        siteId: bindSiteId,
                        certificateId: bindCertId,
                        forceHttps: forceHTTPS,
                      })
                        .then((r) => handleTask(r, t("证书绑定", "Certificate binding")))
                        .catch((e) => sdk.message.error(formatAPIError(e, t)))
                    }
                  >
                    {t("绑定证书到站点", "Bind certificate to site")}
                  </Button>
                </Space>
                <Table
                  size="small"
                  rowKey="id"
                  pagination={{ pageSize: 6 }}
                  scroll={{ x: "max-content" }}
                  rowClassName={(row) => highlightClass("certificates", row.id)}
                  dataSource={certificates}
                  columns={[
                    { title: t("域名", "Domains"), dataIndex: "name", ellipsis: true },
                    { title: t("来源", "Source"), dataIndex: "kind", width: 100 },
                    { title: t("到期时间", "Expires at"), dataIndex: "expiresAt", width: 200 },
                    {
                      title: t("续签", "Renew"),
                      width: 100,
                      render: (_, row) => (
                        <Button
                          size="small"
                          onClick={() =>
                            void postJSON<{ taskId: string }>(sdk, "/resources/certificate-renew", {
                              id: row.id,
                            })
                              .then((r) => handleTask(r, t("证书续签", "Certificate renewal")))
                              .catch((e) => sdk.message.error(formatAPIError(e, t)))
                          }
                        >
                          {t("续签", "Renew")}
                        </Button>
                      ),
                    },
                  ]}
                />
              </Space>
            ),
          },
          {
            key: "compose",
            label: `Compose (${composeList.length})`,
            children: (
              <Table
                size="small"
                rowKey="id"
                pagination={{ pageSize: 6 }}
                scroll={{ x: "max-content" }}
                dataSource={composeList}
                columns={[
                  { title: t("项目名称", "Project name"), dataIndex: "name" },
                  { title: t("来源", "Source"), dataIndex: "kind", width: 120 },
                  {
                    title: t("部署", "Deploy"),
                    width: 120,
                    render: (_, row) => (
                      <Popconfirm
                        title={t(`部署 Compose 项目 ${row.name}？`, `Deploy Compose project ${row.name}?`)}
                        onConfirm={() =>
                          void postJSON<{ taskId: string }>(sdk, "/resources/compose-deploy", {
                            name: row.name,
                          })
                            .then((r) => handleTask(r, t("Compose 部署", "Compose deployment")))
                            .catch((e) => sdk.message.error(formatAPIError(e, t)))
                        }
                      >
                        <Button size="small" type="primary">
                          {t("立即部署", "Deploy now")}
                        </Button>
                      </Popconfirm>
                    ),
                  },
                ]}
              />
            ),
          },
          {
            key: "apps",
            label: t(`系统应用 (${apps.length})`, `System apps (${apps.length})`),
            children: (
              <Table
                size="small"
                rowKey="id"
                pagination={{ pageSize: 8 }}
                scroll={{ x: "max-content" }}
                dataSource={apps}
                columns={[
                  { title: "ID", dataIndex: "id", width: 140 },
                  { title: t("应用名", "Application name"), dataIndex: "name" },
                  {
                    title: t("操作", "Actions"),
                    width: 340,
                    render: (_, row) => {
                      const isRuntime = RUNTIME_PROJECT_TYPES.has(row.id);
                      return (
                        <Space wrap size={4}>
                          <Button
                            size="small"
                            onClick={() =>
                              void sdk
                                .api(`/resources/app-status?id=${encodeURIComponent(row.id)}`)
                                .then((st) =>
                                  openOutput(
                                    t(`应用状态 · ${row.name}`, `Application status · ${row.name}`),
                                    JSON.stringify(st, null, 2),
                                  ),
                                )
                                .catch((e) => sdk.message.error(formatAPIError(e, t)))
                            }
                          >
                            {t("状态", "Status")}
                          </Button>
                          {isRuntime ? (
                            <Tooltip
                              title={t(
                                "运行时环境不支持系统服务启停，请使用「状态」查看安装情况",
                                "The runtime cannot start or stop system services. Use Status to view installation details.",
                              )}
                            >
                              <Space size={4}>
                                <Button size="small" disabled>
                                  {t("启动", "Start")}
                                </Button>
                                <Button size="small" disabled>
                                  {t("停止", "Stop")}
                                </Button>
                                <Button size="small" disabled>
                                  {t("重启", "Restart")}
                                </Button>
                                <Button size="small" disabled>
                                  {t("重载", "Reload")}
                                </Button>
                              </Space>
                            </Tooltip>
                          ) : (
                            <>
                              <Popconfirm
                                title={t(`启动应用 ${row.name}？`, `Start application ${row.name}?`)}
                                onConfirm={() => controlApp(row.id, "start")}
                              >
                                <Button size="small">{t("启动", "Start")}</Button>
                              </Popconfirm>
                              <Popconfirm
                                title={t(`停止应用 ${row.name}？`, `Stop application ${row.name}?`)}
                                onConfirm={() => controlApp(row.id, "stop")}
                              >
                                <Button size="small" danger>
                                  {t("停止", "Stop")}
                                </Button>
                              </Popconfirm>
                              <Popconfirm
                                title={t(`重启应用 ${row.name}？`, `Restart application ${row.name}?`)}
                                onConfirm={() => controlApp(row.id, "restart")}
                              >
                                <Button size="small">{t("重启", "Restart")}</Button>
                              </Popconfirm>
                              <Popconfirm
                                title={t(`重载应用 ${row.name}？`, `Reload application ${row.name}?`)}
                                onConfirm={() => controlApp(row.id, "reload")}
                              >
                                <Button size="small">{t("重载", "Reload")}</Button>
                              </Popconfirm>
                            </>
                          )}
                        </Space>
                      );
                    },
                  },
                ]}
              />
            ),
          },
        ]}
      />

      {/* AntD Modal 默认通过 Portal 挂载到 body，这里必须显式包一层 data-panel-plugin，
          同时附加内联换行样式，确保作用域 CSS 与换行策略在任意模式下均生效。 */}
      <Modal
        open={outputOpen}
        title={outputTitle}
        onCancel={() => setOutputOpen(false)}
        footer={
          <Button type="primary" onClick={() => setOutputOpen(false)}>
            {t("关闭", "Close")}
          </Button>
        }
        width={780}
      >
        <div data-panel-plugin="ezpanel-demo-plugin">
          <Space direction="vertical" size="small" style={{ width: "100%" }}>
            <Space wrap style={{ width: "100%", justifyContent: "space-between" }}>
              {logQuery ? (
                <Space wrap size="small">
                  {logQuery.kind === "site" && (
                    <Select<"access" | "error">
                      size="small"
                      style={{ width: 110 }}
                      value={logQuery.logType}
                      onChange={(logType) => {
                        const next = { ...logQuery, logType };
                        setLogQuery(next);
                        void fetchLogs(next);
                      }}
                      options={[
                        { value: "access", label: t("访问日志", "Access log") },
                        { value: "error", label: t("错误日志", "Error log") },
                      ]}
                    />
                  )}
                  <Select<number>
                    size="small"
                    style={{ width: 100 }}
                    value={logQuery.lines}
                    onChange={(lines) => {
                      const next = { ...logQuery, lines };
                      setLogQuery(next);
                      void fetchLogs(next);
                    }}
                    options={[
                      { value: 100, label: t("100 行", "100 lines") },
                      { value: 200, label: t("200 行", "200 lines") },
                      { value: 500, label: t("500 行", "500 lines") },
                    ]}
                  />
                  {logQuery.kind === "site" && (
                    <Input
                      size="small"
                      style={{ width: 180 }}
                      value={logQuery.keyword}
                      onChange={(e) => setLogQuery({ ...logQuery, keyword: e.target.value })}
                      onPressEnter={() => void fetchLogs(logQuery)}
                      placeholder={t("关键字过滤，回车查询", "Filter by keyword and press Enter")}
                      allowClear
                    />
                  )}
                  <Button size="small" loading={logLoading} onClick={() => void fetchLogs(logQuery)}>
                    {t("刷新日志", "Refresh logs")}
                  </Button>
                </Space>
              ) : (
                <span />
              )}
              <Space size="small">
                <Typography.Text className="cs-muted">{t("自动换行", "Wrap lines")}</Typography.Text>
                <Switch size="small" checked={wrapLog} onChange={setWrapLog} />
              </Space>
            </Space>
            <pre
              className={`cs-pre cs-modal-pre${wrapLog ? "" : " cs-pre--nowrap"}`}
              style={{
                whiteSpace: wrapLog ? "pre-wrap" : "pre",
                overflowWrap: wrapLog ? "anywhere" : "normal",
                wordBreak: wrapLog ? "break-word" : "normal",
                overflow: "auto",
                maxHeight: "60vh",
                maxWidth: "100%",
                boxSizing: "border-box",
              }}
            >
              {outputContent}
            </pre>
          </Space>
        </div>
      </Modal>
    </Space>
  );
}
