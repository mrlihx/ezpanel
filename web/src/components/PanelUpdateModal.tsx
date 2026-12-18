import { t as translate } from '../i18n';
import {
  Fragment,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Descriptions,
  Modal,
  Select,
  Space,
  Spin,
  Tag,
  Typography,
} from 'antd';
import {
  applyPanelUpdate,
  checkPanelUpdate,
  dismissPanelUpdateError,
  panelStatus,
  savePanelReleaseSource,
  type PanelStatus,
} from '../api/sysinfo';
import { language, t } from '../i18n';
import { LOCAL_NODE_ID, useNodeStore } from '../stores/node';

export default function PanelUpdateModal({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const { message, modal } = App.useApp();
  const client = useQueryClient();
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const [checking, setChecking] = useState(false);
  const [updating, setUpdating] = useState(false);
  const [restarting, setRestarting] = useState(false);
  const [updateError, setUpdateError] = useState('');
  const pollRef = useRef<number | null>(null);
  const pollRequest = useRef<AbortController | null>(null);
  const reloadTimer = useRef<number | null>(null);
  const openRef = useRef(open);
  useLayoutEffect(() => {
    openRef.current = open;
  }, [open]);

  const statusKey = ['panel-status', activeNodeId] as const;

  const statusQuery = useQuery({
    queryKey: statusKey,
    queryFn: ({ signal }) => panelStatus(signal),
    enabled: open,
    staleTime: 30000,
  });
  const sourceMutation = useMutation({
    mutationFn: savePanelReleaseSource,
    onSuccess: (next) => {
      client.setQueryData<PanelStatus>(statusKey, next);
      void message.success(translate('ui.update_source_saved'));
    },
  });

  useEffect(() => {
    return () => {
      if (pollRef.current !== null) window.clearInterval(pollRef.current);
      if (reloadTimer.current !== null)
        window.clearTimeout(reloadTimer.current);
      pollRef.current = null;
      reloadTimer.current = null;
      pollRequest.current?.abort();
      pollRequest.current = null;
    };
  }, [open]);

  const data = statusQuery.data;

  async function handleCheck() {
    if (checking || updating) return;
    setChecking(true);
    setUpdateError('');
    try {
      const next = await checkPanelUpdate();
      client.setQueryData<PanelStatus>(statusKey, next);
      if (next.hasUpdate) {
        void message.info(
          translate('ui.new_version_found_v', next.latestVersion),
        );
      } else {
        void message.success(
          translate('ui.current_is_the_latest_version_v', next.panelVersion),
        );
      }
    } finally {
      setChecking(false);
    }
  }

  function startPollAfterRestart(expectedVersion: string, expectedTag: string) {
    if (pollRef.current !== null) {
      window.clearInterval(pollRef.current);
      pollRef.current = null;
    }
    pollRequest.current?.abort();
    pollRequest.current = null;
    if (!openRef.current) return;
    setRestarting(true);
    let attempts = 0;
    pollRef.current = window.setInterval(async () => {
      if (pollRequest.current) return;
      attempts++;
      if (attempts > 35) {
        if (pollRef.current !== null) window.clearInterval(pollRef.current);
        pollRef.current = null;
        setRestarting(false);
        setUpdating(false);
        setUpdateError(
          translate('ui.please_refresh_the_page_to_see_the_current'),
        );
        return;
      }
      const controller = new AbortController();
      pollRequest.current = controller;
      try {
        const headers: Record<string, string> = { 'X-Panel-Request': '1' };
        if (activeNodeId && activeNodeId !== LOCAL_NODE_ID) {
          headers['X-Panel-Node'] = activeNodeId;
        }
        const res = await fetch('/api/sysinfo/panel-status', {
          credentials: 'same-origin',
          cache: 'no-store',
          signal: controller.signal,
          headers,
        });
        if (!res.ok) return;
        const payload = (await res.json()) as {
          code?: number;
          data?: PanelStatus;
        };
        if (controller.signal.aborted || payload.code !== 0 || !payload.data)
          return;
        const latest = payload.data;
        if (latest.lastUpdateError) {
          if (pollRef.current !== null) {
            window.clearInterval(pollRef.current);
            pollRef.current = null;
          }
          setRestarting(false);
          setUpdating(false);
          setUpdateError(latest.lastUpdateError);
          client.setQueryData<PanelStatus>(statusKey, latest);
          return;
        }
        if (
          latest.currentTag
            ? latest.currentTag === expectedTag
            : !expectedTag.includes('-r') &&
              latest.panelVersion === expectedVersion
        ) {
          if (pollRef.current !== null) {
            window.clearInterval(pollRef.current);
            pollRef.current = null;
          }
          setRestarting(false);
          setUpdating(false);
          void message.success(
            translate(
              'ui.panel_updated_to_to_be_refreshed',
              latest.currentTag || `v${latest.panelVersion}`,
            ),
          );
          reloadTimer.current = window.setTimeout(() => {
            if (activeNodeId && activeNodeId !== LOCAL_NODE_ID) {
              void client.invalidateQueries();
              onClose();
            } else {
              window.location.reload();
            }
          }, 800);
        }
      } catch {
        // 重启期间请求可能暂时失败，下一轮继续检查。
      } finally {
        if (pollRequest.current === controller) pollRequest.current = null;
      }
    }, 2500);
  }

  function confirmApply() {
    if (!data?.latestTag) return;
    modal.confirm({
      title: translate(
        'ui.update_the_panel_to',
        data.latestVersion,
        data.latestTag,
      ),
      content: translate('ui.the_panel_will_verify_the_official_signature_and'),
      okText: translate('ui.update_immediately'),
      cancelText: translate('ui.cancel_2'),
      onOk: async () => {
        setUpdating(true);
        setUpdateError('');
        try {
          const res = await applyPanelUpdate(data.latestTag);
          if (res.updating) {
            startPollAfterRestart(res.targetVersion, res.targetTag);
          }
        } catch (err) {
          setUpdating(false);
          setUpdateError(
            err instanceof Error
              ? err.message
              : translate(
                  'ui.panel_update_failed_original_version_not_affected',
                ),
          );
        }
      },
    });
  }

  const rollbackError = updateError || data?.lastUpdateError || '';

  return (
    <Modal
      open={open}
      title={translate('ui.check_panel_updates')}
      width={560}
      maskClosable={!updating && !restarting}
      closable={!updating && !restarting}
      keyboard={!updating && !restarting}
      onCancel={onClose}
      footer={
        <Space>
          <Button
            disabled={updating || restarting}
            loading={checking}
            onClick={() => void handleCheck()}
          >
            {translate('ui.check_again')}
          </Button>
          {data?.hasUpdate && (
            <Button
              type="primary"
              loading={updating || restarting}
              onClick={confirmApply}
            >
              {translate('ui.update_online_immediately')}
            </Button>
          )}
          <Button disabled={updating || restarting} onClick={onClose}>
            {translate('ui.close_2')}
          </Button>
        </Space>
      }
      destroyOnHidden
    >
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        {rollbackError && (
          <Alert
            type="error"
            showIcon
            closable={!updating && !restarting}
            onClose={() => {
              setUpdateError('');
              void dismissPanelUpdateError();
              client.setQueryData<PanelStatus>(statusKey, (old) =>
                old ? { ...old, lastUpdateError: '' } : old,
              );
            }}
            message={translate(
              'ui.last_update_failed_auto_retrieval_protection',
            )}
            description={rollbackError}
          />
        )}
        {restarting ? (
          <div style={{ textAlign: 'center', padding: '28px 0' }}>
            <Spin size="large" />
            <Typography.Paragraph style={{ marginTop: 16, marginBottom: 4 }}>
              {translate(
                'ui.replacing_program_and_restarting_panel_service_do_not',
              )}
            </Typography.Paragraph>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {translate('ui.if_a_new_version_of_the_health_check')}
            </Typography.Text>
          </div>
        ) : (
          <>
            <Descriptions
              size="small"
              bordered
              column={1}
              items={[
                {
                  key: 'source',
                  label: translate('ui.preferred_update_source'),
                  children: (
                    <Select
                      style={{ minWidth: 144 }}
                      value={data?.releaseSource ?? 'auto'}
                      options={[
                        { value: 'auto', label: translate('ui.auto') },
                        { value: 'github', label: 'GitHub' },
                        { value: 'gitee', label: 'Gitee' },
                      ]}
                      disabled={!data || checking || updating}
                      loading={sourceMutation.isPending}
                      onChange={(value) => sourceMutation.mutate(value)}
                    />
                  ),
                },
                {
                  key: 'current',
                  label: translate('ui.current_version'),
                  children: (
                    <Typography.Text code>
                      {data?.currentTag || `v${data?.panelVersion || '--'}`}
                    </Typography.Text>
                  ),
                },
                {
                  key: 'latest',
                  label: translate('ui.latest_version'),
                  children: data?.latestVersion ? (
                    <Space size={8} wrap>
                      <Typography.Text code>
                        v{data.latestVersion}
                      </Typography.Text>
                      <Typography.Text
                        type="secondary"
                        style={{ fontSize: 12 }}
                      >
                        ({data.latestTag})
                      </Typography.Text>
                      {data.hasUpdate ? (
                        <Tag color="red">{translate('ui.updateable')}</Tag>
                      ) : (
                        <Tag color="success">
                          {translate('ui.it_s_the_latest')}
                        </Tag>
                      )}
                    </Space>
                  ) : (
                    <Typography.Text type="secondary">
                      {translate(
                        'ui.version_information_is_unavailable_select_check_again',
                      )}
                    </Typography.Text>
                  ),
                },
                ...(data?.releaseUrl
                  ? [
                      {
                        key: 'release',
                        label: translate('ui.release_notes'),
                        children: (
                          <a
                            href={data.releaseUrl}
                            target="_blank"
                            rel="noreferrer"
                          >
                            {translate('ui.view_release_details')}
                          </a>
                        ),
                      },
                    ]
                  : []),
              ]}
            />
            {data?.releaseNotes && <ReleaseNotes notes={data.releaseNotes} />}
          </>
        )}
      </Space>
    </Modal>
  );
}

function renderInlineMarkdown(text: string): ReactNode[] {
  const nodes: ReactNode[] = [];
  const pattern =
    /(`[^`]+`|\*\*[^*\n]+\*\*|\*[^*\n]+\*|\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\))/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  let key = 0;
  while ((match = pattern.exec(text)) !== null) {
    if (match.index > lastIndex) {
      nodes.push(text.slice(lastIndex, match.index));
    }
    const token = match[0];
    if (token.startsWith('`')) {
      nodes.push(
        <code
          key={key++}
          style={{
            padding: '1px 5px',
            borderRadius: 4,
            background: 'rgba(128, 128, 136, 0.14)',
            fontSize: '0.92em',
            fontFamily:
              'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
          }}
        >
          {token.slice(1, -1)}
        </code>,
      );
    } else if (token.startsWith('**')) {
      nodes.push(<strong key={key++}>{token.slice(2, -2)}</strong>);
    } else if (token.startsWith('*')) {
      nodes.push(<em key={key++}>{token.slice(1, -1)}</em>);
    } else if (match[2] && match[3]) {
      nodes.push(
        <a key={key++} href={match[3]} target="_blank" rel="noreferrer">
          {match[2]}
        </a>,
      );
    }
    lastIndex = pattern.lastIndex;
  }
  if (lastIndex < text.length) {
    nodes.push(text.slice(lastIndex));
  }
  return nodes;
}

function renderMarkdownBlocks(notes: string): ReactNode[] {
  const lines = notes.replace(/\r\n/g, '\n').split('\n');
  const blocks: ReactNode[] = [];
  let i = 0;
  let key = 0;

  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) {
      i++;
      continue;
    }

    if (line.trim().startsWith('```')) {
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith('```')) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      blocks.push(
        <pre
          key={key++}
          style={{
            margin: '6px 0',
            padding: '8px 10px',
            borderRadius: 6,
            background: 'rgba(128, 128, 136, 0.12)',
            overflowX: 'auto',
            fontSize: 12,
            lineHeight: 1.5,
          }}
        >
          <code>{codeLines.join('\n')}</code>
        </pre>,
      );
      continue;
    }

    const heading = /^(#{1,4})\s+(.+)$/.exec(line.trim());
    if (heading) {
      const level = heading[1].length;
      const fontSize = level <= 2 ? 14 : 13;
      blocks.push(
        <div
          key={key++}
          style={{
            fontSize,
            fontWeight: 600,
            margin: blocks.length === 0 ? '0 0 6px' : '10px 0 6px',
            lineHeight: 1.4,
          }}
        >
          {renderInlineMarkdown(heading[2].trim())}
        </div>,
      );
      i++;
      continue;
    }

    if (line.trim().startsWith('>')) {
      const quoteLines: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith('>')) {
        quoteLines.push(lines[i].trim().replace(/^>\s?/, ''));
        i++;
      }
      blocks.push(
        <blockquote
          key={key++}
          style={{
            margin: '6px 0',
            paddingLeft: 10,
            borderLeft: '3px solid rgba(128, 128, 136, 0.35)',
            opacity: 0.88,
          }}
        >
          {quoteLines.map((q, idx) => (
            <Fragment key={idx}>
              {idx > 0 && <br />}
              {renderInlineMarkdown(q)}
            </Fragment>
          ))}
        </blockquote>,
      );
      continue;
    }

    if (/^\s*([-*+]|\d+\.)\s+/.test(line)) {
      const ordered = /^\s*\d+\.\s+/.test(line);
      const items: { indent: number; text: string }[] = [];
      while (i < lines.length && /^\s*([-*+]|\d+\.)\s+/.test(lines[i])) {
        const match = /^(\s*)(?:[-*+]|\d+\.)\s+(.*)$/.exec(lines[i]);
        if (match) {
          items.push({ indent: match[1].length, text: match[2] });
        }
        i++;
      }
      const ListTag = ordered ? 'ol' : 'ul';
      blocks.push(
        <ListTag
          key={key++}
          style={{
            margin: '4px 0 6px',
            paddingLeft: 18,
          }}
        >
          {items.map((item, idx) => (
            <li
              key={idx}
              style={{
                marginBottom: 4,
                marginLeft: item.indent >= 2 ? 14 : 0,
                listStyleType:
                  !ordered && item.indent >= 2 ? 'circle' : undefined,
              }}
            >
              {renderInlineMarkdown(item.text)}
            </li>
          ))}
        </ListTag>,
      );
      continue;
    }

    const paragraph: string[] = [];
    while (
      i < lines.length &&
      lines[i].trim() &&
      !/^\s*(#{1,4}\s+|```|>|([-*+]|\d+\.)\s+)/.test(lines[i])
    ) {
      paragraph.push(lines[i].trim());
      i++;
    }
    blocks.push(
      <p key={key++} style={{ margin: '0 0 6px' }}>
        {paragraph.map((p, idx) => (
          <Fragment key={idx}>
            {idx > 0 && <br />}
            {renderInlineMarkdown(p)}
          </Fragment>
        ))}
      </p>,
    );
  }

  return blocks;
}

export function ReleaseNotes({ notes }: { notes: string }) {
  const content = (
    <div
      style={{
        maxHeight: 240,
        overflow: 'auto',
        padding: '10px 14px',
        borderRadius: 8,
        background: 'rgba(128, 128, 136, 0.06)',
        fontSize: 12.5,
        lineHeight: 1.65,
      }}
    >
      {renderMarkdownBlocks(notes)}
    </div>
  );
  return language === 'en' && /\p{Script=Han}/u.test(notes) ? (
    <details>
      <summary>{t('ui.view_original_release_notes')}</summary>
      {content}
    </details>
  ) : (
    content
  );
}
