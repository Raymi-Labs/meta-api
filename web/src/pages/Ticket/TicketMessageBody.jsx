import React, { useEffect, useState } from 'react';
import { Image, Typography } from '@douyinfe/semi-ui';
import { useTranslation } from 'react-i18next';
import ReactMarkdown from 'react-markdown';
import remarkBreaks from 'remark-breaks';
import remarkGfm from 'remark-gfm';
import { SKIP, visit } from 'unist-util-visit';
import { API } from '../../helpers/apiCore';
import './ticket-message.css';

export function conversationMessages(messages) {
  return (messages || []).filter((msg) => msg.sender_role !== 'system');
}

function ReplyImage({ file, base }) {
  const { t } = useTranslation();
  const [src, setSrc] = useState('');
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let active = true;
    let url;
    setFailed(false);
    setSrc('');
    API.get(base + '/attachment/' + file.id + '/download', {
      responseType: 'blob',
      skipGlobalLoading: true,
      skipErrorHandler: true,
    })
      .then(({ data }) => {
        if (active) {
          url = URL.createObjectURL(data);
          setSrc(url);
        }
      })
      .catch(() => {
        if (active) setFailed(true);
      });
    return () => {
      active = false;
      if (url) URL.revokeObjectURL(url);
    };
  }, [base, file.id]);
  if (failed)
    return (
      <Typography.Text type='tertiary'>
        {file.filename} · {t('加载失败')}
      </Typography.Text>
    );
  return (
    src && (
      <Image
        src={src}
        alt={file.filename}
        style={{ maxWidth: '100%', maxHeight: 240, objectFit: 'contain' }}
      />
    )
  );
}

// Rich-text editors can put an anchor inside <code>. Turndown then stores
// the whole Markdown link as inline code, including in older ticket replies.
function remarkTicketEndpointLinks() {
  return (tree) => {
    visit(tree, (node, index, parent) => {
      if (node.type === 'link' || node.type === 'linkReference') return SKIP;
      if (
        node.type !== 'inlineCode' ||
        !/^\[https?:\/\//i.test(node.value) ||
        !node.value.endsWith(')')
      ) {
        return;
      }

      const blocks = this.parse(node.value).children;
      const inline = blocks[0]?.children;
      const link = inline?.[0];
      if (
        blocks.length !== 1 ||
        inline?.length !== 1 ||
        link?.type !== 'link' ||
        link.children.length !== 1 ||
        link.children[0].type !== 'text' ||
        !/^https?:\/\//i.test(link.url)
      ) {
        return;
      }

      const label = link.children[0].value;
      try {
        if (new URL(label).href === new URL(link.url).href) {
          parent.children[index] = link;
        }
      } catch {
        // Leave malformed endpoint examples as literal code.
      }
    });
  };
}

const components = {
  a: ({ href, children }) => (
    <a href={href} target='_blank' rel='noopener noreferrer'>
      {children}
    </a>
  ),
  // Only authenticated ticket attachments load automatically.
  img: ({ src, alt }) => (
    <a href={src} target='_blank' rel='noopener noreferrer'>
      {alt || src}
    </a>
  ),
};

export default function TicketMessageBody({ message, base }) {
  return (
    <div
      className='ticket-message'
      style={{ maxWidth: '100%', overflowX: 'auto' }}
    >
      <ReactMarkdown
        remarkPlugins={[remarkGfm, remarkBreaks, remarkTicketEndpointLinks]}
        components={components}
      >
        {message.body}
      </ReactMarkdown>
      {message.attachments
        ?.filter((file) =>
          ['image/png', 'image/jpeg', 'image/gif', 'image/webp'].includes(
            file.mime_type,
          ),
        )
        .map((file) => (
          <ReplyImage key={file.id} file={file} base={base} />
        ))}
    </div>
  );
}
