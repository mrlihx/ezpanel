import { t as translate } from '../../i18n';
import { Fragment, useState, type ReactNode } from 'react';
import { Alert, Button, Modal, Segmented, Skeleton } from 'antd';
import { useQuery } from '@tanstack/react-query';
import {
  downloadFile,
  filePreviewUrl,
  files,
  isMarkdownFile,
  type FileEntry,
} from '../../api/file';
import { MONO_FONT } from '../../styles/tokens';

function renderInlineMarkdown(text: string): ReactNode[] {
  const nodes: ReactNode[] = [];
  const pattern =
    /(`[^`]+`|\*\*[^*]+\*\*|\*[^*]+\*|\[([^\]]+)\]\((https?:\/\/[^)\s]+|\/[^)\s]*)\))/g;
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
            fontFamily: MONO_FONT,
            background: 'rgba(128,128,128,0.14)',
            padding: '1px 5px',
            borderRadius: 4,
            fontSize: '0.9em',
          }}
        >
          {token.slice(1, -1)}
        </code>,
      );
    } else if (token.startsWith('**')) {
      nodes.push(<strong key={key++}>{token.slice(2, -2)}</strong>);
    } else if (token.startsWith('*')) {
      nodes.push(<em key={key++}>{token.slice(1, -1)}</em>);
    } else if (token.startsWith('[')) {
      const label = match[2];
      const href = match[3];
      nodes.push(
        <a
          key={key++}
          href={href}
          target="_blank"
          rel="noopener noreferrer"
          style={{ color: '#1677ff' }}
        >
          {label}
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

function renderMarkdownBlocks(markdown: string): ReactNode[] {
  const lines = markdown.replace(/\r\n/g, '\n').split('\n');
  const blocks: ReactNode[] = [];
  let i = 0;
  let key = 0;

  while (i < lines.length) {
    const line = lines[i];

    // Fenced code block
    if (/^\s*```/.test(line)) {
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !/^\s*```/.test(lines[i])) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      blocks.push(
        <pre
          key={key++}
          style={{
            fontFamily: MONO_FONT,
            background: 'rgba(128,128,128,0.1)',
            padding: 12,
            borderRadius: 6,
            overflowX: 'auto',
            fontSize: 13,
            lineHeight: 1.5,
          }}
        >
          <code>{codeLines.join('\n')}</code>
        </pre>,
      );
      continue;
    }

    // Blank line
    if (line.trim() === '') {
      i++;
      continue;
    }

    // Heading
    const headingMatch = line.match(/^(#{1,6})\s+(.*)$/);
    if (headingMatch) {
      const level = headingMatch[1].length;
      const content = renderInlineMarkdown(headingMatch[2]);
      const sizes = [24, 20, 17, 15, 14, 13];
      blocks.push(
        <div
          key={key++}
          style={{
            fontSize: sizes[level - 1],
            fontWeight: 600,
            margin: '14px 0 8px',
            borderBottom:
              level <= 2 ? '1px solid rgba(128,128,128,0.2)' : 'none',
            paddingBottom: level <= 2 ? 4 : 0,
          }}
        >
          {content}
        </div>,
      );
      i++;
      continue;
    }

    // Horizontal rule
    if (/^\s*([-*_])\1{2,}\s*$/.test(line)) {
      blocks.push(
        <hr
          key={key++}
          style={{
            border: 'none',
            borderTop: '1px solid rgba(128,128,128,0.25)',
            margin: '12px 0',
          }}
        />,
      );
      i++;
      continue;
    }

    // Blockquote
    if (/^\s*>\s?/.test(line)) {
      const quoteLines: string[] = [];
      while (i < lines.length && /^\s*>\s?/.test(lines[i])) {
        quoteLines.push(lines[i].replace(/^\s*>\s?/, ''));
        i++;
      }
      blocks.push(
        <blockquote
          key={key++}
          style={{
            borderLeft: '3px solid #1677ff',
            margin: '8px 0',
            padding: '4px 12px',
            opacity: 0.85,
          }}
        >
          {quoteLines.map((ql, idx) => (
            <div key={idx}>{renderInlineMarkdown(ql)}</div>
          ))}
        </blockquote>,
      );
      continue;
    }

    // Table
    if (
      line.includes('|') &&
      i + 1 < lines.length &&
      /^\s*\|?[\s:-]+\|[\s|:-]*$/.test(lines[i + 1])
    ) {
      const splitRow = (row: string) =>
        row
          .trim()
          .replace(/^\|/, '')
          .replace(/\|$/, '')
          .split('|')
          .map((cell) => cell.trim());
      const headers = splitRow(line);
      i += 2;
      const bodyRows: string[][] = [];
      while (
        i < lines.length &&
        lines[i].includes('|') &&
        lines[i].trim() !== ''
      ) {
        bodyRows.push(splitRow(lines[i]));
        i++;
      }
      blocks.push(
        <div key={key++} style={{ overflowX: 'auto', margin: '10px 0' }}>
          <table
            style={{
              width: '100%',
              borderCollapse: 'collapse',
              fontSize: 13,
            }}
          >
            <thead>
              <tr>
                {headers.map((h, idx) => (
                  <th
                    key={idx}
                    style={{
                      border: '1px solid rgba(128,128,128,0.25)',
                      padding: '6px 10px',
                      textAlign: 'left',
                      background: 'rgba(128,128,128,0.08)',
                    }}
                  >
                    {renderInlineMarkdown(h)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {bodyRows.map((row, rIdx) => (
                <tr key={rIdx}>
                  {headers.map((_, cIdx) => (
                    <td
                      key={cIdx}
                      style={{
                        border: '1px solid rgba(128,128,128,0.25)',
                        padding: '6px 10px',
                      }}
                    >
                      {renderInlineMarkdown(row[cIdx] ?? '')}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>,
      );
      continue;
    }

    // Unordered list
    if (/^\s*[-*+]\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\s*[-*+]\s+/.test(lines[i])) {
        items.push(lines[i].replace(/^\s*[-*+]\s+/, ''));
        i++;
      }
      blocks.push(
        <ul key={key++} style={{ margin: '6px 0', paddingLeft: 22 }}>
          {items.map((item, idx) => (
            <li key={idx} style={{ marginBottom: 4 }}>
              {renderInlineMarkdown(item)}
            </li>
          ))}
        </ul>,
      );
      continue;
    }

    // Ordered list
    if (/^\s*\d+\.\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
        items.push(lines[i].replace(/^\s*\d+\.\s+/, ''));
        i++;
      }
      blocks.push(
        <ol key={key++} style={{ margin: '6px 0', paddingLeft: 22 }}>
          {items.map((item, idx) => (
            <li key={idx} style={{ marginBottom: 4 }}>
              {renderInlineMarkdown(item)}
            </li>
          ))}
        </ol>,
      );
      continue;
    }

    // Paragraph
    const paraLines: string[] = [];
    while (
      i < lines.length &&
      lines[i].trim() !== '' &&
      !/^\s*(```|#{1,6}\s|>\s?|[-*+]\s|\d+\.\s|([-*_])\2{2,}\s*$)/.test(
        lines[i],
      )
    ) {
      paraLines.push(lines[i]);
      i++;
    }
    blocks.push(
      <p key={key++} style={{ margin: '8px 0', lineHeight: 1.7 }}>
        {paraLines.map((pl, idx) => (
          <Fragment key={idx}>
            {idx > 0 && <br />}
            {renderInlineMarkdown(pl)}
          </Fragment>
        ))}
      </p>,
    );
  }

  return blocks;
}

export default function FilePreview({
  entry,
  onClose,
  onEdit,
}: {
  entry: FileEntry;
  onClose: () => void;
  onEdit?: (path: string) => void;
}) {
  const isMd = isMarkdownFile(entry.name);
  const url = filePreviewUrl(entry.path);
  const [mediaError, setMediaError] = useState(false);
  const [mdMode, setMdMode] = useState<'preview' | 'source'>('preview');

  const mdContent = useQuery({
    queryKey: ['file-md-preview', entry.path, entry.modTime],
    enabled: isMd,
    queryFn: ({ signal }) =>
      files<{ content: string }>('/content', {
        params: { path: entry.path },
        signal,
      }),
    retry: false,
    refetchOnWindowFocus: false,
  });

  const preview = useQuery({
    queryKey: ['file-preview', entry.path, entry.modTime],
    enabled: !isMd,
    queryFn: async ({ signal }) => {
      const response = await fetch(url, { method: 'HEAD', signal });
      if (!response.ok)
        throw new Error(
          translate('ui.could_not_preview_this_file_please_download_to'),
        );
      return response.headers.get('Content-Type') ?? '';
    },
    retry: false,
    refetchOnWindowFocus: false,
  });

  const kind = (preview.data ?? '').split(';')[0].trim().toLowerCase();

  return (
    <Modal
      open
      title={
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            paddingRight: 28,
            gap: 12,
          }}
        >
          <span>{entry.name}</span>
          {isMd && (
            <Segmented
              size="small"
              value={mdMode}
              onChange={(val) => setMdMode(val as 'preview' | 'source')}
              options={[
                { label: translate('ui.preview'), value: 'preview' },
                { label: translate('ui.source_3'), value: 'source' },
              ]}
            />
          )}
        </div>
      }
      width={880}
      onCancel={onClose}
      footer={[
        ...(isMd && onEdit
          ? [
              <Button
                key="edit"
                onClick={() => {
                  onClose();
                  onEdit(entry.path);
                }}
              >
                {translate('ui.edit_3')}
              </Button>,
            ]
          : []),
        ...(kind === 'application/pdf'
          ? [
              <Button key="open" href={url} target="_blank" rel="noopener">
                {translate('ui.open_in_new_tab')}
              </Button>,
            ]
          : []),
        <Button key="download" onClick={() => void downloadFile(entry.path)}>
          {translate('ui.download_3')}
        </Button>,
        <Button key="close" type="primary" onClick={onClose}>
          {translate('ui.close_2')}
        </Button>,
      ]}
    >
      <div className="file-preview-content">
        {isMd ? (
          mdContent.isPending ? (
            <Skeleton active />
          ) : mdContent.error ? (
            <Alert
              type="warning"
              showIcon
              message={
                mdContent.error.message ||
                translate('ui.unable_to_read_markdown_file')
              }
            />
          ) : mdMode === 'source' ? (
            <pre
              style={{
                fontFamily: MONO_FONT,
                fontSize: 13,
                lineHeight: 1.6,
                maxHeight: '65vh',
                overflow: 'auto',
                margin: 0,
                padding: 12,
                background: 'rgba(128,128,128,0.08)',
                borderRadius: 6,
                whiteSpace: 'pre-wrap',
                wordBreak: 'break-word',
                width: '100%',
              }}
            >
              {mdContent.data?.content ?? ''}
            </pre>
          ) : (
            <div
              style={{
                width: '100%',
                maxHeight: '65vh',
                overflowY: 'auto',
                padding: '8px 16px',
                textAlign: 'left',
              }}
            >
              {renderMarkdownBlocks(mdContent.data?.content ?? '')}
            </div>
          )
        ) : preview.isPending ? (
          <Skeleton active />
        ) : preview.error || mediaError ? (
          <Alert
            type="warning"
            showIcon
            message={
              preview.error?.message ??
              translate('ui.your_browser_cannot_play_this_file')
            }
          />
        ) : kind.startsWith('image/') ? (
          <img src={url} alt={entry.name} onError={() => setMediaError(true)} />
        ) : kind.startsWith('audio/') ? (
          <audio
            src={url}
            controls
            preload="metadata"
            onError={() => setMediaError(true)}
          />
        ) : kind.startsWith('video/') ? (
          <video
            src={url}
            controls
            playsInline
            preload="metadata"
            onError={() => setMediaError(true)}
          />
        ) : kind === 'application/pdf' ? (
          <iframe src={url} title={entry.name} />
        ) : (
          <Alert
            type="info"
            showIcon
            message={translate('ui.for_the_time_being_an_online_preview_of')}
          />
        )}
      </div>
    </Modal>
  );
}
