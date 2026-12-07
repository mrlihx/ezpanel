import { translator } from "../i18n";
import { useEffect, useState } from "react";
import { Alert, Button, Card, Descriptions, Input, Space, Table, Tag, Typography } from "antd";
import type { PanelSDK } from "../panel-sdk";
import { formatAPIError, postJSON } from "../api";

interface SecurityStatus {
  firewallEnabled: boolean;
  firewallRules: number;
  hardeningEnabled: boolean;
  hardeningRules: number;
  hardeningCheckedAt?: string;
  wafEnabled: boolean;
}

interface AuditRecord {
  id: number;
  action: string;
  target: string;
  taskId?: string;
  phase: string;
  success: boolean;
  errorCode: number;
  createdAt: string;
}

interface CredentialCheck {
  slot: string;
  summary: { configured: boolean; byteLength: number; fingerprint: string };
}

/**
 * 凭据与审计视图：
 * 展示系统安全概要与加固扫描（Host.SecurityStatus / ScanHardening）、
 * 外部凭据槽脱敏指纹（Host.Credential）、插件任务归属查询（Host.Task & sdk.showTask）
 * 以及本插件的 Host 审计历史分页（Host.AuditHistory）。
 */
export default function SecurityView({ sdk }: { sdk: PanelSDK }) {
  const t = translator(sdk.language);
  const [sec, setSec] = useState<SecurityStatus>();
  const [secError, setSecError] = useState("");
  const [audits, setAudits] = useState<AuditRecord[]>([]);
  const [auditTotal, setAuditTotal] = useState(0);
  const [auditError, setAuditError] = useState("");
  const [page, setPage] = useState(1);
  const [cred, setCred] = useState<CredentialCheck>();
  const [taskIdInput, setTaskIdInput] = useState("");
  const [taskSummary, setTaskSummary] = useState("");
  const [refreshSeq, setRefreshSeq] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setSecError("");
    setAuditError("");
    void Promise.all([
      sdk.api<SecurityStatus>("/extensions/security", { signal: controller.signal }).then(
        (s) => {
          if (!controller.signal.aborted) setSec(s);
        },
        (err) => {
          if (!controller.signal.aborted) setSecError(formatAPIError(err, t));
        },
      ),
      sdk
        .api<{ list: AuditRecord[]; total: number }>(`/extensions/audit?page=${page}&size=10`, {
          signal: controller.signal,
        })
        .then(
          (a) => {
            if (!controller.signal.aborted) {
              setAudits(a?.list || []);
              setAuditTotal(a?.total || 0);
            }
          },
          (err) => {
            if (!controller.signal.aborted) setAuditError(formatAPIError(err, t));
          },
        ),
    ]);
    return () => controller.abort();
  }, [sdk, t, page, refreshSeq]);

  const checkCredential = async () => {
    try {
      const res = await sdk.api<CredentialCheck>("/extensions/credential?slot=demo-api-key");
      setCred(res);
      sdk.message.success(t("已读取绑定凭据的脱敏指纹", "Read the bound credential fingerprint"));
    } catch (err) {
      sdk.message.error(formatAPIError(err, t));
    }
  };

  const queryTask = async () => {
    try {
      const res = await sdk.api(`/extensions/task?id=${encodeURIComponent(taskIdInput)}`);
      setTaskSummary(JSON.stringify(res, null, 2));
    } catch (err) {
      sdk.message.error(formatAPIError(err, t));
    }
  };

  return (
    <Space direction="vertical" size="middle" style={{ width: "100%" }}>
      <div className="cs-grid">
        <Card
          size="small"
          title={t(
            "系统安全概要与加固扫描（Host.SecurityStatus / ScanHardening）",
            "Security overview and hardening scan (Host.SecurityStatus / ScanHardening)",
          )}
          extra={
            <Button
              size="small"
              type="primary"
              onClick={() =>
                void postJSON<{ taskId: string }>(sdk, "/extensions/security/scan", {})
                  .then((r) => {
                    sdk.message.success(
                      t(`已提交加固扫描：${r.taskId}`, `Hardening scan submitted: ${r.taskId}`),
                    );
                    sdk.showTask?.(r.taskId);
                  })
                  .catch((e) => sdk.message.error(formatAPIError(e, t)))
              }
            >
              {t("提交加固检查", "Run hardening scan")}
            </Button>
          }
        >
          {secError ? (
            <Alert type="error" showIcon message={secError} />
          ) : sec ? (
            <Descriptions column={2} size="small">
              <Descriptions.Item label={t("防火墙", "Firewall")}>
                <Tag color={sec.firewallEnabled ? "green" : "default"}>
                  {sec.firewallEnabled
                    ? t(`启用 (${sec.firewallRules} 规则)`, `Enabled (${sec.firewallRules} rules)`)
                    : t("关闭", "Off")}
                </Tag>
              </Descriptions.Item>
              <Descriptions.Item label="WAF">
                <Tag color={sec.wafEnabled ? "green" : "default"}>
                  {sec.wafEnabled ? t("启用", "Enabled") : t("关闭", "Off")}
                </Tag>
              </Descriptions.Item>
              <Descriptions.Item label={t("系统加固", "System hardening")}>
                <Tag color={sec.hardeningEnabled ? "green" : "default"}>
                  {sec.hardeningEnabled
                    ? t(`启用 (${sec.hardeningRules} 项)`, `Enabled (${sec.hardeningRules} items)`)
                    : t("关闭", "Off")}
                </Tag>
              </Descriptions.Item>
              <Descriptions.Item label={t("最近检查", "Last check")}>
                {sec.hardeningCheckedAt || "-"}
              </Descriptions.Item>
            </Descriptions>
          ) : (
            <Typography.Text className="cs-muted">
              {t("正在加载安全状态...", "Loading security status…")}
            </Typography.Text>
          )}
        </Card>

        <Card
          size="small"
          title={t(
            "外部凭据槽（Host.Credential：demo-api-key）",
            "External credential slot (Host.Credential: demo-api-key)",
          )}
        >
          <Space direction="vertical" style={{ width: "100%" }}>
            <Typography.Text className="cs-muted">
              {t(
                "在「面板设置 → 外部凭据」创建密钥并在插件「应用商店 → 插件设置 → 授权」绑定到 demo-api-key 槽位。",
                "Create a key under Panel settings → External credentials and bind it to demo-api-key under App Store → Plugin settings → Access.",
              )}
            </Typography.Text>
            <Button onClick={() => void checkCredential()}>
              {t("读取凭据脱敏指纹", "Read credential fingerprint")}
            </Button>
            {cred && (
              <Alert
                type="success"
                showIcon
                message={t(
                  `槽位 ${cred.slot}：已配置 (${cred.summary.byteLength} 字节 · SHA256:${cred.summary.fingerprint})`,
                  `Slot ${cred.slot}: configured (${cred.summary.byteLength} bytes · SHA256: ${cred.summary.fingerprint})`,
                )}
              />
            )}
          </Space>
        </Card>
      </div>

      <Card
        size="small"
        title={t(
          "插件任务归属查询（Host.Task & sdk.showTask）",
          "Plugin task lookup (Host.Task and sdk.showTask)",
        )}
      >
        <Space direction="vertical" style={{ width: "100%" }}>
          <Space wrap>
            <Input
              style={{ width: 280 }}
              value={taskIdInput}
              onChange={(e) => setTaskIdInput(e.target.value)}
              placeholder={t(
                "输入本插件提交或执行的 taskId",
                "Enter a task ID for a task submitted or run by this plugin",
              )}
            />
            <Button type="primary" disabled={!taskIdInput} onClick={() => void queryTask()}>
              {t("Host.Task 查询", "Query Host.Task")}
            </Button>
            <Button disabled={!taskIdInput} onClick={() => sdk.showTask?.(taskIdInput)}>
              {t("打开任务抽屉", "Open task drawer")}
            </Button>
          </Space>
          {taskSummary && <pre className="cs-pre">{taskSummary}</pre>}
        </Space>
      </Card>

      <Card
        size="small"
        title={t(
          `插件审计日志（Host.AuditHistory · 共 ${auditTotal} 条）`,
          `Plugin audit log (Host.AuditHistory · ${auditTotal})`,
        )}
        extra={
          <Button size="small" onClick={() => setRefreshSeq((n) => n + 1)}>
            {t("刷新", "Refresh")}
          </Button>
        }
      >
        {auditError && <Alert type="error" showIcon message={auditError} style={{ marginBottom: 12 }} />}
        <Table
          size="small"
          rowKey="id"
          scroll={{ x: "max-content" }}
          dataSource={audits}
          pagination={{
            current: page,
            pageSize: 10,
            total: auditTotal,
            onChange: (next) => setPage(next),
          }}
          columns={[
            { title: t("动作", "Action"), dataIndex: "action", width: 160 },
            { title: t("目标", "Target"), dataIndex: "target", ellipsis: true },
            {
              title: t("结果", "Result"),
              dataIndex: "success",
              width: 90,
              render: (v: boolean) => (
                <Tag color={v ? "green" : "red"}>{v ? t("成功", "Success") : t("失败", "Failed")}</Tag>
              ),
            },
            { title: t("错误码", "Error code"), dataIndex: "errorCode", width: 80 },
            { title: t("时间", "Time"), dataIndex: "createdAt", width: 190 },
          ]}
        />
      </Card>
    </Space>
  );
}
