import { useEffect, useMemo, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import {
  Badge,
  Button,
  Empty,
  Flex,
  Input,
  Modal,
  Tag,
  Typography,
  theme,
  type InputRef,
} from 'antd';
import { ArrowRight, ExternalLink, Search, Server, Star } from 'lucide-react';
import { useLocation, useNavigate } from 'react-router-dom';
import { t as translate } from '../i18n';
import { LOCAL_NODE_ID, useNodeStore, type ManagedNode } from '../stores/node';
import { switchNode } from '../utils/nodeUrl';

export function nodeEnvTagColor(envTag: ManagedNode['envTag']): string {
  switch (envTag) {
    case 'prod':
      return 'volcano';
    case 'staging':
      return 'blue';
    case 'dev':
      return 'green';
    case 'custom':
      return 'purple';
    default:
      return 'default';
  }
}

export function nodeEnvLabel(envTag: ManagedNode['envTag']): string {
  switch (envTag) {
    case 'prod':
      return translate('ui.node_env_prod');
    case 'staging':
      return translate('ui.node_env_staging');
    case 'dev':
      return translate('ui.node_env_dev');
    case 'custom':
      return translate('ui.node_env_custom');
    default:
      return translate('ui.node_local');
  }
}

export function nodeStatusBadge(
  status: ManagedNode['lastStatus'],
): 'success' | 'error' | 'warning' | 'default' {
  switch (status) {
    case 'online':
      return 'success';
    case 'offline':
      return 'error';
    case 'auth_error':
      return 'warning';
    default:
      return 'default';
  }
}

export default function NodeQuickSwitchModal({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const { token } = theme.useToken();
  const nodes = useNodeStore((s) => s.nodes);
  const activeNodeId = useNodeStore((s) => s.activeNodeId);
  const navigate = useNavigate();
  const location = useLocation();
  const queryClient = useQueryClient();
  const [keyword, setKeyword] = useState('');
  const [selectedIndex, setSelectedIndex] = useState(0);
  const inputRef = useRef<InputRef>(null);

  useEffect(() => {
    if (open) {
      const timer = window.setTimeout(() => inputRef.current?.focus(), 30);
      return () => window.clearTimeout(timer);
    }
  }, [open]);

  const closeModal = () => {
    setKeyword('');
    setSelectedIndex(0);
    onClose();
  };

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

  const clampedIndex =
    filtered.length > 0 ? Math.min(selectedIndex, filtered.length - 1) : 0;

  const choose = (node: ManagedNode) => {
    closeModal();
    if (node.id === activeNodeId) return;
    switchNode(node.id, {
      navigate,
      queryClient,
      currentPath: location.pathname,
    });
  };

  return (
    <Modal
      open={open}
      onCancel={closeModal}
      footer={null}
      closable={false}
      width={540}
      styles={{ body: { padding: 12 } }}
      destroyOnHidden
    >
      <Input
        ref={inputRef}
        prefix={<Search size={15} style={{ color: token.colorTextTertiary }} />}
        placeholder={translate('ui.node_quick_switch_placeholder')}
        value={keyword}
        allowClear
        size="large"
        variant="borderless"
        onChange={(e) => {
          setKeyword(e.target.value);
          setSelectedIndex(0);
        }}
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown') {
            e.preventDefault();
            if (filtered.length > 0) {
              setSelectedIndex((prev) => (prev + 1) % filtered.length);
            }
          } else if (e.key === 'ArrowUp') {
            e.preventDefault();
            if (filtered.length > 0) {
              setSelectedIndex(
                (prev) => (prev - 1 + filtered.length) % filtered.length,
              );
            }
          } else if (e.key === 'Enter') {
            const target = filtered[clampedIndex];
            if (target) {
              e.preventDefault();
              choose(target);
            }
          }
        }}
      />
      <div
        style={{
          borderTop: `1px solid ${token.colorBorderSecondary}`,
          marginTop: 6,
          paddingTop: 8,
          maxHeight: 340,
          overflowY: 'auto',
        }}
      >
        {filtered.length === 0 ? (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={translate('ui.node_no_match')}
            style={{ margin: '24px 0' }}
          />
        ) : (
          filtered.map((node, idx) => {
            const selected = idx === clampedIndex;
            const current = node.id === activeNodeId;
            return (
              <Flex
                key={node.id}
                align="center"
                justify="space-between"
                gap={8}
                onMouseEnter={() => setSelectedIndex(idx)}
                onClick={() => choose(node)}
                style={{
                  padding: '8px 10px',
                  borderRadius: 8,
                  cursor: 'pointer',
                  background: selected
                    ? token.controlItemBgActive
                    : 'transparent',
                }}
              >
                <Flex align="center" gap={8} style={{ minWidth: 0, flex: 1 }}>
                  <Badge status={nodeStatusBadge(node.lastStatus)} />
                  <Typography.Text strong={current} ellipsis>
                    {node.name}
                  </Typography.Text>
                  {node.pinned && node.id !== LOCAL_NODE_ID && (
                    <Star
                      size={12}
                      fill="#faad14"
                      color="#faad14"
                      style={{ flexShrink: 0 }}
                    />
                  )}
                  <Tag
                    color={nodeEnvTagColor(node.envTag)}
                    style={{ marginInlineEnd: 0 }}
                  >
                    {nodeEnvLabel(node.envTag)}
                  </Tag>
                  {node.endpoint && (
                    <Typography.Text
                      type="secondary"
                      ellipsis
                      style={{ fontSize: 12 }}
                    >
                      {node.endpoint}
                    </Typography.Text>
                  )}
                </Flex>
                <Flex align="center" gap={6} style={{ flexShrink: 0 }}>
                  {current && (
                    <Tag color="processing" style={{ marginInlineEnd: 0 }}>
                      {translate('ui.node_current')}
                    </Tag>
                  )}
                  <Button
                    type="text"
                    size="small"
                    title={translate('ui.node_open_new_tab')}
                    icon={<ExternalLink size={13} />}
                    onClick={(e) => {
                      e.stopPropagation();
                      window.open(
                        `/?node=${encodeURIComponent(node.id)}`,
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
      <Flex
        justify="space-between"
        align="center"
        style={{
          borderTop: `1px solid ${token.colorBorderSecondary}`,
          marginTop: 8,
          paddingTop: 8,
          paddingInline: 4,
        }}
      >
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {translate('ui.node_quick_switch_keys_hint')}
        </Typography.Text>
        <Button
          type="link"
          size="small"
          icon={<Server size={13} />}
          onClick={() => {
            closeModal();
            navigate('/nodes');
          }}
        >
          {translate('ui.node_enter_center')} <ArrowRight size={13} />
        </Button>
      </Flex>
    </Modal>
  );
}
