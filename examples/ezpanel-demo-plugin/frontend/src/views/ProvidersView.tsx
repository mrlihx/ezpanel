import { version } from "../../package.json";
import { translator } from "../i18n";
import { useEffect, useState } from "react";
import { Alert, Button, Card, Input, Space, Switch, Table, Tag, Typography } from "antd";
import type { PanelSDK } from "../panel-sdk";
import { formatAPIError, formatBytes, postJSON } from "../api";

interface StateResponse {
  state: {
    notices: Array<{
      channelId: string;
      target: string;
      title: string;
      message: string;
      time: string;
    }>;
    dnsRecords: Record<string, string[]>;
    dnsOps: Array<{ action: string; name: string; value: string; time: string }>;
    deployHooks: Array<{
      project: string;
      phase: string;
      status: string;
      taskId: string;
      blocked: boolean;
      time: string;
    }>;
    blockNextBeforeHook: boolean;
    storageOps: Array<{
      operation: string;
      folder: string;
      key: string;
      size: number;
      sha256: string;
      success: boolean;
      error?: string;
      time: string;
    }>;
    serviceCalls: Array<{ caller: string; name: string; input: string; time: string }>;
    probeHealthy: boolean;
    probeMessage: string;
  };
  storageObjects: Array<{ path: string; size: number; modifiedAt: string }>;
}

/**
 * 扩展渠道与钩子视图：
 * 集中展示通知渠道收件箱（OnNotification）、自定义监控探针（OnMonitorCheck）、
 * 备份存储渠道与已存对象（OnBackupStorage）、ACME DNS TXT 记录与变更历史（OnDNSChange）、
 * Compose 部署前后置钩子（OnDeployment）、插件间服务（OnService）以及 OIDC SSO 说明。
 */
export default function ProvidersView({ sdk }: { sdk: PanelSDK }) {
  const t = translator(sdk.language);
  const [data, setData] = useState<StateResponse>();
  const [probeMsg, setProbeMsg] = useState(t("自定义探针状态更新", "Update custom probe status"));
  const [serviceOutput, setServiceOutput] = useState("");
  const [error, setError] = useState("");
  const [refreshSeq, setRefreshSeq] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    void sdk
      .api<StateResponse>("/extensions/state", { signal: controller.signal })
      .then((res) => setData(res))
      .catch((err) => {
        if (!controller.signal.aborted) setError(formatAPIError(err, t));
      });
    return () => controller.abort();
  }, [sdk, t, refreshSeq]);

  const dnsRows = Object.entries(data?.state.dnsRecords || {}).map(([name, values]) => ({
    name,
    values,
  }));

  const toggleProbe = async (healthy: boolean) => {
    try {
      await postJSON(sdk, "/extensions/probe", { healthy, message: probeMsg });
      sdk.message.success(
        healthy ? t("探针已设为健康", "Probe set to healthy") : t("探针已设为异常", "Probe set to unhealthy"),
      );
      setRefreshSeq((n) => n + 1);
    } catch (err) {
      sdk.message.error(formatAPIError(err, t));
    }
  };

  return (
    <Space direction="vertical" size="middle" style={{ width: "100%" }}>
      {error && <Alert type="error" showIcon message={error} />}

      <Space>
        <Button size="small" onClick={() => setRefreshSeq((n) => n + 1)}>
          {t("刷新扩展状态", "Refresh providers")}
        </Button>
      </Space>

      <div className="cs-grid">
        <Card
          size="small"
          title={t("通知渠道收件箱（OnNotification）", "Notification inbox (OnNotification)")}
          extra={
            <Button
              size="small"
              onClick={() =>
                void postJSON(sdk, "/extensions/inbox/clear", {})
                  .then(() => setRefreshSeq((n) => n + 1))
                  .catch((e) => sdk.message.error(formatAPIError(e, t)))
              }
            >
              {t("清空", "Clear")}
            </Button>
          }
        >
          <Table
            size="small"
            rowKey={(r, i) => `${r.channelId}-${i}`}
            pagination={{ pageSize: 4 }}
            scroll={{ x: "max-content" }}
            dataSource={[...(data?.state.notices || [])].reverse()}
            columns={[
              { title: t("目标", "Target"), dataIndex: "target", width: 100 },
              { title: t("标题", "Title"), dataIndex: "title", width: 130 },
              { title: t("正文", "Message"), dataIndex: "message", ellipsis: true },
            ]}
          />
        </Card>

        <Card
          size="small"
          title={t("自定义监控检测探针（OnMonitorCheck）", "Custom monitoring probe (OnMonitorCheck)")}
        >
          <Space direction="vertical" style={{ width: "100%" }}>
            <Space wrap>
              <Tag color={data?.state.probeHealthy ? "green" : "red"}>
                custom-probe: {data?.state.probeHealthy ? "Healthy" : "Unhealthy"}
              </Tag>
              <Typography.Text className="cs-muted">{data?.state.probeMessage}</Typography.Text>
            </Space>
            <Input
              value={probeMsg}
              onChange={(e) => setProbeMsg(e.target.value)}
              placeholder={t("探针返回文案", "Probe message")}
            />
            <Space wrap>
              <Button type="primary" onClick={() => void toggleProbe(true)}>
                {t("设为健康", "Set healthy")}
              </Button>
              <Button danger onClick={() => void toggleProbe(false)}>
                {t("模拟异常（触发告警规则）", "Simulate failure (triggers alert rules)")}
              </Button>
            </Space>
          </Space>
        </Card>
      </div>

      <Card
        size="small"
        title={t(
          "备份存储渠道（OnBackupStorage：Demo 私有存储）",
          "Backup storage (OnBackupStorage: Demo private storage)",
        )}
      >
        <Space direction="vertical" size="middle" style={{ width: "100%" }}>
          <Typography.Text className="cs-muted">
            {t(
              "在「面板设置 → 备份设置」可添加类型为「Demo 私有存储」的备份渠道。已存储对象：",
              "Add a Demo private storage channel under Panel settings → Backup settings. Stored objects:",
            )}
            {data?.storageObjects.length || 0} {t("个", "objects")}
          </Typography.Text>
          <div className="cs-grid">
            <Table
              size="small"
              rowKey={(r, i) => `${r.operation}-${r.key}-${i}`}
              pagination={{ pageSize: 4 }}
              scroll={{ x: "max-content" }}
              dataSource={[...(data?.state.storageOps || [])].reverse()}
              columns={[
                { title: t("操作", "Operation"), dataIndex: "operation", width: 80 },
                { title: t("目录", "Directory"), dataIndex: "folder", width: 110 },
                { title: "Key", dataIndex: "key", ellipsis: true },
                {
                  title: t("大小", "Size"),
                  dataIndex: "size",
                  width: 90,
                  render: (v: number) => (v ? formatBytes(v) : "-"),
                },
                {
                  title: t("结果", "Result"),
                  dataIndex: "success",
                  width: 80,
                  render: (ok: boolean) => (
                    <Tag color={ok ? "green" : "red"}>{ok ? t("成功", "Success") : t("失败", "Failed")}</Tag>
                  ),
                },
              ]}
            />
            <Table
              size="small"
              rowKey="path"
              pagination={{ pageSize: 4 }}
              scroll={{ x: "max-content" }}
              dataSource={data?.storageObjects || []}
              columns={[
                { title: t("已存对象路径", "Stored object path"), dataIndex: "path", ellipsis: true },
                {
                  title: t("大小", "Size"),
                  dataIndex: "size",
                  width: 90,
                  render: (v: number) => formatBytes(v),
                },
                { title: t("修改时间", "Modified at"), dataIndex: "modifiedAt", width: 180 },
              ]}
            />
          </div>
        </Space>
      </Card>

      <div className="cs-grid">
        <Card size="small" title={t("ACME DNS 验证渠道（OnDNSChange）", "ACME DNS validation (OnDNSChange)")}>
          <Space direction="vertical" size="middle" style={{ width: "100%" }}>
            <Table
              size="small"
              rowKey="name"
              pagination={{ pageSize: 4 }}
              scroll={{ x: "max-content" }}
              dataSource={dnsRows}
              columns={[
                { title: t("TXT 记录名", "TXT record name"), dataIndex: "name", ellipsis: true },
                {
                  title: t("当前值列表", "Current values"),
                  dataIndex: "values",
                  render: (vals: string[]) => vals.map((v) => <Tag key={v}>{v}</Tag>),
                },
              ]}
            />
            <Table
              size="small"
              rowKey={(r, i) => `${r.name}-${r.time}-${i}`}
              pagination={{ pageSize: 4 }}
              scroll={{ x: "max-content" }}
              dataSource={[...(data?.state.dnsOps || [])].reverse()}
              columns={[
                {
                  title: t("操作", "Operation"),
                  dataIndex: "action",
                  width: 90,
                  render: (a: string) => <Tag color={a === "present" ? "green" : "orange"}>{a}</Tag>,
                },
                { title: t("记录名", "Record name"), dataIndex: "name", ellipsis: true },
                { title: t("值", "Value"), dataIndex: "value", ellipsis: true },
              ]}
            />
          </Space>
        </Card>

        <Card
          size="small"
          title={t("Compose 部署钩子（OnDeployment）", "Compose deployment hooks (OnDeployment)")}
          extra={
            <Space>
              <Typography.Text className="cs-muted">
                {t("拦截下次前置钩子", "Block the next pre-deployment hook")}
              </Typography.Text>
              <Switch
                checked={Boolean(data?.state.blockNextBeforeHook)}
                onChange={(checked) =>
                  void postJSON(sdk, "/extensions/deploy-hook-policy", {
                    blockNextBefore: checked,
                  })
                    .then(() => setRefreshSeq((n) => n + 1))
                    .catch((e) => sdk.message.error(formatAPIError(e, t)))
                }
              />
            </Space>
          }
        >
          <Table
            size="small"
            rowKey={(r, i) => `${r.taskId}-${r.phase}-${i}`}
            pagination={{ pageSize: 5 }}
            scroll={{ x: "max-content" }}
            dataSource={[...(data?.state.deployHooks || [])].reverse()}
            columns={[
              { title: t("项目", "Project"), dataIndex: "project" },
              { title: t("阶段", "Phase"), dataIndex: "phase", width: 80 },
              { title: t("状态", "Status"), dataIndex: "status", width: 90 },
              {
                title: t("拦截", "Blocked"),
                dataIndex: "blocked",
                width: 70,
                render: (b: boolean) => (b ? <Tag color="red">{t("是", "Yes")}</Tag> : t("否", "No")),
              },
            ]}
          />
        </Card>
      </div>

      <div className="cs-grid">
        <Card
          size="small"
          title={t(
            "插件间服务提供方（OnService：echo-service / summary-service）",
            "Plugin services (OnService: echo-service / summary-service)",
          )}
        >
          <Space direction="vertical" size="small" style={{ width: "100%" }}>
            <Space wrap>
              <Button
                size="small"
                onClick={() =>
                  void postJSON(sdk, "/extensions/service-selftest", {
                    name: "echo-service",
                    payload: JSON.stringify({ hello: "ezpanel" }),
                  })
                    .then((res) => {
                      setServiceOutput(JSON.stringify(res, null, 2));
                      setRefreshSeq((n) => n + 1);
                    })
                    .catch((e) => sdk.message.error(formatAPIError(e, t)))
                }
              >
                {t("本地自测 echo-service", "Test echo-service locally")}
              </Button>
              <Button
                size="small"
                onClick={() =>
                  void postJSON(sdk, "/extensions/service-selftest", {
                    name: "summary-service",
                    payload: "{}",
                  })
                    .then((res) => {
                      setServiceOutput(JSON.stringify(res, null, 2));
                      setRefreshSeq((n) => n + 1);
                    })
                    .catch((e) => sdk.message.error(formatAPIError(e, t)))
                }
              >
                {t("本地自测 summary-service", "Test summary-service locally")}
              </Button>
            </Space>
            {serviceOutput && <pre className="cs-pre">{serviceOutput}</pre>}
            <Table
              size="small"
              rowKey={(r, i) => `${r.caller}-${r.time}-${i}`}
              pagination={{ pageSize: 4 }}
              scroll={{ x: "max-content" }}
              dataSource={[...(data?.state.serviceCalls || [])].reverse()}
              columns={[
                { title: t("调用方", "Caller"), dataIndex: "caller", width: 130 },
                { title: t("服务名", "Service"), dataIndex: "name", width: 140 },
                { title: t("入参摘要", "Input summary"), dataIndex: "input", ellipsis: true },
              ]}
            />
            <Typography.Text className="cs-muted">
              {t("在其他插件的清单中声明", "In the other plugin’s manifest, declare")}{" "}
              <Typography.Text code>{`dependencies: { ${sdk.pluginId}: "${version}" }`}</Typography.Text>{" "}
              {t(
                "与 services.call 后，可通过 Host.CallService 调用本插件服务。",
                "and services.call to access this plugin via Host.CallService.",
              )}
            </Typography.Text>
          </Space>
        </Card>

        <Card
          size="small"
          title={t("企业 OIDC 单点登录与兼容模式命令说明", "Enterprise OIDC SSO and compatibility mode")}
        >
          <Space direction="vertical" size="small" style={{ width: "100%" }}>
            <Typography.Text>
              1. <strong>ssoProvider</strong>
              {t(
                "：本插件已注册「Demo 企业 SSO」，启用后可在面板「系统设置 → 单点登录」配置 OIDC 签发者、客户端 ID、密钥与账号 sub 绑定（PKCE + 一次性 State）。",
                ": This plugin registers Demo enterprise SSO. Once enabled, configure the issuer, client ID, secret, and account sub binding under Panel settings → Single sign-on (PKCE and one-time state).",
              )}
            </Typography.Text>
            <Typography.Text className="cs-muted">
              2. <strong>exec.run / execAllow</strong>
              {t(
                "：Linux 新装插件默认启用 systemd 沙箱，与 exec.run 互斥（沙箱插件直接运行自带程序）；如需演示兼容模式特权桥接，须移除 manifest 中的 sandbox 字段并声明 execAllow。",
                ": On Linux, fresh installs use the systemd sandbox, where plugins run their own programs. To demonstrate the compatibility-mode exec.run bridge, remove sandbox from the manifest and declare execAllow.",
              )}
            </Typography.Text>
          </Space>
        </Card>
      </div>
    </Space>
  );
}
