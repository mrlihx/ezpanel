import { translator } from "../i18n";
import { useEffect, useState } from "react";
import { Alert, Button, Card, Input, Space, Steps, Table, Tag, Typography } from "antd";
import type { PanelSDK } from "../panel-sdk";
import { formatAPIError, postJSON } from "../api";

interface JobRun {
  jobId: string;
  taskId: string;
  trigger: string;
  step?: string;
  summary: string;
  time: string;
}

interface EventRow {
  id: string;
  name: string;
  status: string;
  siteId?: string;
  resourceId?: string;
  taskId: string;
  receivedAt: string;
}

interface ExtensionStateResponse {
  state: {
    jobRuns: JobRun[];
    events: EventRow[];
  };
}

/**
 * 任务与事件视图：
 * 展示 OnJob（带参数任务 + 多步骤工作流）、Webhook 触发签名模板、
 * OnEvent（5 类面板事件订阅与幂等去重）、以及 Host.Notify 通知发送。
 */
export default function AutomationView({ sdk }: { sdk: PanelSDK }) {
  const t = translator(sdk.language);
  const [jobs, setJobs] = useState<JobRun[]>([]);
  const [events, setEvents] = useState<EventRow[]>([]);
  const [title, setTitle] = useState(t("能力 Demo 告警测试", "Demo alert"));
  const [message, setMessage] = useState(
    t(
      "这是一条通过 Host.Notify 发送的插件测试通知。",
      "This is a test notification sent through Host.Notify.",
    ),
  );
  const [error, setError] = useState("");
  const [refreshSeq, setRefreshSeq] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    void sdk
      .api<ExtensionStateResponse>("/extensions/state", { signal: controller.signal })
      .then((res) => {
        setJobs(res.state?.jobRuns || []);
        setEvents(res.state?.events || []);
      })
      .catch((err) => {
        if (!controller.signal.aborted) setError(formatAPIError(err, t));
      });
    return () => controller.abort();
  }, [sdk, t, refreshSeq]);

  const webhookCurl = `TS=$(date +%s)
PATH_STR="/plugin-webhooks/${sdk.pluginId}/staged-workflow"
BODY='{"params":{"NOTE":"ci-deploy"}}'
SIG=$(printf '%s\\n%s\\n%s' "$PATH_STR" "$TS" "$BODY" | openssl dgst -sha256 -hmac "$WEBHOOK_SECRET" -hex | awk '{print $NF}')
curl -X POST "https://YOUR_PANEL$PATH_STR" \\
  -H "Content-Type: application/json" \\
  -H "X-Panel-Request: 1" \\
  -H "X-Ezpanel-Timestamp: $TS" \\
  -H "X-Ezpanel-Signature: $SIG" \\
  -d "$BODY"`;

  const copyCurl = async () => {
    try {
      await navigator.clipboard.writeText(webhookCurl);
      sdk.message.success(t("已复制 Webhook 签名请求示例", "Copied the signed webhook request example"));
    } catch {
      sdk.message.info(
        t(
          "当前隔离上下文无法访问剪贴板，请直接手动复制下方代码块",
          "Clipboard access is unavailable in this frame. Copy the command below.",
        ),
      );
    }
  };

  return (
    <Space direction="vertical" size="middle" style={{ width: "100%" }}>
      {error && <Alert type="error" showIcon message={error} />}

      <Card
        size="small"
        title={t("任务类型与多步骤顺序工作流说明（OnJob）", "Job types and sequential workflows (OnJob)")}
      >
        <Space direction="vertical" size="small" style={{ width: "100%" }}>
          <Typography.Text>
            1. <Tag color="blue">quick-inspect</Tag>{" "}
            {t(
              "参数化巡检任务：声明 4 个非秘密字段（text / number / boolean / select），可在「应用商店 → 插件设置 → 授权」手动传参运行或配置 Cron 定时执行。",
              "Parameterized check: defines four non-secret fields (text, number, boolean, select). Run it with parameters or schedule it with Cron under App Store → Plugin settings → Access.",
            )}
          </Typography.Text>
          <Typography.Text>
            2. <Tag color="purple">staged-workflow</Tag>{" "}
            {t(
              "多步骤工作流（支持 Webhook）：按顺序执行以下 3 个步骤（单步超时 2 分钟，全流程 10 分钟，共用同一个 taskId）：",
              "Multi-step workflow with webhook support: runs these three steps in order. Each step has a 2-minute timeout, with a 10-minute overall timeout and a shared taskId.",
            )}
          </Typography.Text>
          <Steps
            size="small"
            current={2}
            items={[
              {
                title: "check-env",
                description: t("校验配置与 Host 连通性", "Validate configuration and Host connectivity"),
              },
              {
                title: "collect-metrics",
                description: t("采集 Host.Sysinfo", "Collect data from Host.Sysinfo"),
              },
              {
                title: "write-report",
                description: t("写入 KV 并归档记录", "Write to KV and save the run record"),
              },
            ]}
          />
        </Space>
      </Card>

      <div className="cs-grid">
        <Card
          size="small"
          title={t("发送面板通知（Host.Notify）", "Send a panel notification (Host.Notify)")}
        >
          <Space direction="vertical" style={{ width: "100%" }}>
            <Input
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              addonBefore={t("标题", "Title")}
              maxLength={120}
            />
            <Input.TextArea rows={3} value={message} onChange={(e) => setMessage(e.target.value)} />
            <Space wrap>
              <Button
                type="primary"
                onClick={() =>
                  void postJSON(sdk, "/extensions/notify", { title, message })
                    .then(() => sdk.message.success(t("已发送面板通知", "Notification sent")))
                    .catch((e) => sdk.message.error(formatAPIError(e, t)))
                }
              >
                {t("发送通知", "Send notification")}
              </Button>
              <Typography.Text className="cs-muted">
                {t(
                  "限流：每插件每分钟 1 次；需在「应用商店 → 插件设置 → 授权」选择启用通知渠道。",
                  "Limit: one request per plugin per minute. Enable a notification channel under App Store → Plugin settings → Access.",
                )}
              </Typography.Text>
            </Space>
          </Space>
        </Card>

        <Card
          size="small"
          title={t("Webhook 触发签名示例（jobs.webhook）", "Signed webhook example (jobs.webhook)")}
          extra={
            <Button size="small" onClick={() => void copyCurl()}>
              {t("复制命令", "Copy command")}
            </Button>
          }
        >
          <Space direction="vertical" style={{ width: "100%" }}>
            <Typography.Text className="cs-muted">
              {t("路径：", "Path:")}
              <Typography.Text code>/plugin-webhooks/{sdk.pluginId}/staged-workflow</Typography.Text>
              {t(
                "（时间误差 ≤ 5 分钟，重复签名自动拒绝）",
                "(Allows up to five minutes of clock skew and rejects replayed signatures.)",
              )}
            </Typography.Text>
            <pre className="cs-pre">{webhookCurl}</pre>
          </Space>
        </Card>
      </div>

      <Card
        size="small"
        title={t(
          `任务执行记录（OnJob · 单步与多步骤工作流：${jobs.length} 条）`,
          `Job history (OnJob · single-step and multi-step workflows · ${jobs.length})`,
        )}
        extra={
          <Button size="small" onClick={() => setRefreshSeq((n) => n + 1)}>
            {t("刷新", "Refresh")}
          </Button>
        }
      >
        <Table
          size="small"
          rowKey={(r, i) => `${r.taskId}-${r.step || ""}-${i}`}
          pagination={{ pageSize: 6 }}
          scroll={{ x: "max-content" }}
          dataSource={[...jobs].reverse()}
          columns={[
            { title: t("任务 ID", "Task ID"), dataIndex: "jobId", width: 140 },
            {
              title: t("触发方式", "Trigger"),
              dataIndex: "trigger",
              width: 100,
              render: (v: string) => <Tag color="blue">{v}</Tag>,
            },
            { title: t("步骤", "Step"), dataIndex: "step", width: 130, render: (v?: string) => v || "-" },
            { title: t("执行摘要", "Summary"), dataIndex: "summary", ellipsis: true },
            {
              title: t("面板日志", "Panel log"),
              width: 110,
              render: (_, row) => (
                <Button size="small" onClick={() => sdk.showTask?.(row.taskId)}>
                  {t("查看任务", "View task")}
                </Button>
              ),
            },
          ]}
        />
      </Card>

      <Card
        size="small"
        title={t(
          `已订阅事件投递历史（OnEvent · 按事件 ID 幂等去重：${events.length} 条）`,
          `Subscription history (OnEvent · deduplicated by event ID · ${events.length})`,
        )}
      >
        <Table
          size="small"
          rowKey="id"
          pagination={{ pageSize: 6 }}
          scroll={{ x: "max-content" }}
          dataSource={[...events].reverse()}
          columns={[
            { title: t("事件 ID", "Event ID"), dataIndex: "id", width: 150, ellipsis: true },
            { title: t("事件名", "Event"), dataIndex: "name", width: 210 },
            {
              title: t("状态", "Status"),
              dataIndex: "status",
              width: 100,
              render: (s: string) => <Tag color={s === "success" ? "green" : "red"}>{s}</Tag>,
            },
            { title: t("资源 ID", "Resource ID"), dataIndex: "resourceId", render: (v?: string) => v || "-" },
            { title: t("接收时间", "Received at"), dataIndex: "receivedAt", width: 190 },
          ]}
        />
      </Card>
    </Space>
  );
}
