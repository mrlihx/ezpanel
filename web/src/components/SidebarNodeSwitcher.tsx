import { useMemo, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import {
  Badge,
  Button,
  Empty,
  Flex,
  Input,
  Popover,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import {
  Check,
  ChevronsUpDown,
  ExternalLink,
  Search,
  Server,
  Star,
} from 'lucide-react';
import { useLocation, useNavigate } from 'react-router-dom';
import { t as translate } from '../i18n';
import { LOCAL_NODE_ID, useNodeStore, type ManagedNode } from '../stores/node';
import { switchNode } from '../utils/nodeUrl';
import {
  nodeEnvLabel,
  nodeEnvTagColor,
  nodeStatusBadge,
} from './NodeQuickSwitchModal';

export default function SidebarNodeSwitcher({
  collapsed,
  onSelectDone,
}: {
  collapsed: boolean;
  onSelectDone?: () => void;
}) {
  const { token } = theme.useToken();
  const nodes = useNodeStore((s) => s.nodes);
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const navigate = useNavigate();
  const location = useLocation();
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const [keyword, setKeyword] = useState('');

  const activeNode = useMemo(
    () =>
      nodes.find((n) => n.id === activeNodeId) ??
      nodes.find((n) => n.id === LOCAL_NODE_ID) ?? {
        id: LOCAL_NODE_ID,
        name: translate('ui.node_local'),
        envTag: 'local' as const,
        lastStatus: 'online' as const,
        endpoint: '',
        groupId: '',
        tlsMode: 'system' as const,
      },
    [nodes, activeNodeId],
  );

  const filtered = useMemo(() => {
    const kw = keyword.trim().toLowerCase();
    const sorted = [...nodes].sort((a, b) => {
      if (a.id === LOCAL_NODE_ID) return -1;
      if (b.id === LOCAL_NODE_ID) return 1;
      if (Boolean(a.pinned) !== Boolean(b.pinned)) return a.pinned ? -1 : 1;
      return a.name.localeCompare(b.name);
    });
    if (!kw) return sorted;
    return sorted.filter((n) =>
      [n.name, n.endpoint, n.remark, n.region, n.provider]
        .filter(Boolean)
        .some((v) => v!.toLowerCase().includes(kw)),
    );
  }, [keyword, nodes]);

  const handleChoose = (node: ManagedNode) => {
    setOpen(false);
    setKeyword('');
    onSelectDone?.();
    if (node.id === activeNodeId) return;
    switchNode(node.id, {
      navigate,
      queryClient,
      currentPath: location.pathname,
    });
  };

  const content = (
    <div style={{ width: 280 }}>
      <Input
        size="small"
        allowClear
        prefix={<Search size={13} />}
        placeholder={translate('ui.node_search_placeholder')}
        value={keyword}
        onChange={(e) => setKeyword(e.target.value)}
        style={{ marginBottom: 8 }}
      />
      <div style={{ maxHeight: 260, overflowY: 'auto' }}>
        {filtered.length === 0 ? (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={translate('ui.node_no_match')}
            style={{ margin: '16px 0' }}
          />
        ) : (
          filtered.map((n) => {
            const current = n.id === activeNodeId;
            return (
              <Flex
                key={n.id}
                align="center"
                justify="space-between"
                gap={6}
                className={`panel-node-switcher__item ${current ? 'is-active' : ''}`}
                onClick={() => handleChoose(n)}
              >
                <Flex align="center" gap={6} style={{ minWidth: 0, flex: 1 }}>
                  <Badge status={nodeStatusBadge(n.lastStatus)} />
                  <Typography.Text
                    strong={current}
                    ellipsis
                    style={{ flex: 1 }}
                  >
                    {n.name}
                  </Typography.Text>
                  {n.pinned && n.id !== LOCAL_NODE_ID && (
                    <Star
                      size={11}
                      fill="#faad14"
                      color="#faad14"
                      style={{ flexShrink: 0 }}
                    />
                  )}
                  <Tag
                    color={nodeEnvTagColor(n.envTag)}
                    style={{
                      marginInlineEnd: 0,
                      fontSize: 11,
                      lineHeight: '18px',
                    }}
                  >
                    {nodeEnvLabel(n.envTag)}
                  </Tag>
                </Flex>
                <Flex align="center" gap={2} style={{ flexShrink: 0 }}>
                  {current && (
                    <Check size={13} style={{ color: token.colorPrimary }} />
                  )}
                  <Button
                    type="text"
                    size="small"
                    title={translate('ui.node_open_new_tab')}
                    icon={<ExternalLink size={12} />}
                    onClick={(e) => {
                      e.stopPropagation();
                      window.open(
                        `/?node=${encodeURIComponent(n.id)}`,
                        '_blank',
                        'noopener,noreferrer',
                      );
                    }}
                  />
                </Flex>
              </Flex>
            );
          })
        )}
      </div>
      <div
        style={{
          borderTop: `1px solid ${token.colorBorderSecondary}`,
          marginTop: 8,
          paddingTop: 8,
        }}
      >
        <Button
          type="link"
          size="small"
          block
          onClick={() => {
            setOpen(false);
            setKeyword('');
            onSelectDone?.();
            window.open('/nodes', '_blank', 'noopener,noreferrer');
          }}
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            gap: 6,
          }}
        >
          <Server size={13} />
          <span>{translate('ui.node_enter_center')}</span>
          <ExternalLink size={12} />
        </Button>
      </div>
    </div>
  );

  return (
    <div
      style={{
        paddingInline: collapsed ? 10 : 12,
        paddingTop: 8,
        paddingBottom: 8,
        borderTop: `1px solid ${token.colorBorderSecondary}`,
        flexShrink: 0,
      }}
    >
      <Popover
        trigger="click"
        placement={collapsed ? 'rightBottom' : 'topLeft'}
        open={open}
        onOpenChange={(next) => {
          setOpen(next);
          if (!next) setKeyword('');
        }}
        content={content}
      >
        {collapsed ? (
          <Tooltip
            title={`${activeNode.name} (${nodeEnvLabel(activeNode.envTag)})`}
            placement="right"
          >
            <button
              type="button"
              className="panel-node-switcher__trigger is-collapsed"
              aria-label={translate('ui.node_switch_aria')}
            >
              <Badge status={nodeStatusBadge(activeNode.lastStatus)} />
            </button>
          </Tooltip>
        ) : (
          <button
            type="button"
            className="panel-node-switcher__trigger"
            aria-label={translate('ui.node_switch_aria')}
          >
            <Flex align="center" gap={8} style={{ minWidth: 0, flex: 1 }}>
              <Badge status={nodeStatusBadge(activeNode.lastStatus)} />
              <Typography.Text
                strong
                ellipsis
                style={{
                  fontSize: 13,
                  minWidth: 0,
                  flex: 1,
                  textAlign: 'left',
                }}
              >
                {activeNode.name}
              </Typography.Text>
              <Tag
                color={nodeEnvTagColor(activeNode.envTag)}
                style={{
                  marginInlineEnd: 0,
                  fontSize: 11,
                  lineHeight: '17px',
                  flexShrink: 0,
                }}
              >
                {nodeEnvLabel(activeNode.envTag)}
              </Tag>
            </Flex>
            <ChevronsUpDown
              size={14}
              style={{ opacity: 0.55, flexShrink: 0 }}
            />
          </button>
        )}
      </Popover>
    </div>
  );
}
