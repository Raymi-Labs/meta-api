/*
Copyright (C) 2025 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

import React from 'react';
import {
  Banner,
  Button,
  Collapse,
  Empty,
  Modal,
  Space,
  Spin,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';
import { Copy } from 'lucide-react';
import { timestamp2string } from '../../../../helpers';

const { Text, Title } = Typography;

const ROLE_COLORS = {
  user: 'blue',
  assistant: 'green',
  tool: 'orange',
  system: 'purple',
  developer: 'purple',
};

const PROTOCOL_LABELS = {
  openai_chat: 'OpenAI Chat',
  openai_completions: 'OpenAI Completions',
  claude_messages: 'Claude Messages',
  openai_responses: 'OpenAI Responses',
  gemini: 'Gemini',
};

function renderMediaTags(mediaSummary, t) {
  if (!mediaSummary || typeof mediaSummary !== 'object') return null;
  const entries = Object.entries(mediaSummary).filter(([, v]) => v > 0);
  if (!entries.length) return null;
  return (
    <Space wrap size='tight'>
      <Text size='small' type='tertiary'>
        {t('已剥离媒体')}：
      </Text>
      {entries.map(([kind, count]) => (
        <Tag key={kind} size='small' color='amber'>
          {`${kind} ×${count}`}
        </Tag>
      ))}
    </Space>
  );
}

const preStyle = {
  margin: 0,
  whiteSpace: 'pre-wrap',
  wordBreak: 'break-word',
  fontFamily:
    'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
  fontSize: 12.5,
  lineHeight: 1.6,
  background: 'var(--semi-color-fill-0)',
  borderRadius: 6,
  padding: '10px 12px',
  maxHeight: 360,
  overflowY: 'auto',
};

const RequestContentLogModal = ({
  contentLogModalVisible,
  closeContentLogModal,
  contentLogLoading,
  contentLogError,
  contentLogData,
  contentLogRequestId,
  copyText,
  t,
}) => {
  const req = contentLogData?.request || {};
  const resp = contentLogData?.response || {};
  const messages = Array.isArray(req.messages) ? req.messages : [];
  const toolNames = Array.isArray(req.tool_names) ? req.tool_names : [];
  const respToolCalls = Array.isArray(resp.tool_calls) ? resp.tool_calls : [];

  const handleCopyJSON = (event) => {
    if (!contentLogData) return;
    copyText(event, JSON.stringify(contentLogData, null, 2));
  };

  return (
    <Modal
      visible={contentLogModalVisible}
      onCancel={closeContentLogModal}
      title={
        <Space align='center'>
          <span>{t('请求与模型返回内容')}</span>
          {contentLogRequestId && (
            <Tag size='small' color='grey'>
              {contentLogRequestId}
            </Tag>
          )}
        </Space>
      }
      width={860}
      style={{ maxWidth: '94vw' }}
      bodyStyle={{ maxHeight: '74vh', overflowY: 'auto' }}
      footer={
        <Space>
          {contentLogData && (
            <Button
              size='small'
              icon={<Copy size={14} />}
              onClick={handleCopyJSON}
            >
              {t('复制完整 JSON')}
            </Button>
          )}
          <Button onClick={closeContentLogModal}>{t('关闭')}</Button>
        </Space>
      }
    >
      <Spin spinning={contentLogLoading}>
        {contentLogError ? (
          <Banner type='danger' closeIcon={null} description={contentLogError} />
        ) : !contentLogData ? (
          !contentLogLoading && <Empty description={t('暂无内容记录')} />
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            <div
              style={{
                display: 'flex',
                flexWrap: 'wrap',
                gap: 8,
                padding: '10px 12px',
                borderRadius: 8,
                background: 'var(--semi-color-fill-0)',
              }}
            >
              <Tag color='blue'>
                {PROTOCOL_LABELS[contentLogData.protocol] ||
                  contentLogData.protocol ||
                  '-'}
              </Tag>
              <Tag color='cyan'>{contentLogData.model_name || '-'}</Tag>
              {contentLogData.upstream_model_name &&
                contentLogData.upstream_model_name !==
                  contentLogData.model_name && (
                  <Tag color='indigo'>
                    {`${t('映射')}: ${contentLogData.upstream_model_name}`}
                  </Tag>
                )}
              <Tag color={contentLogData.is_success ? 'green' : 'red'}>
                {contentLogData.is_success
                  ? `${t('成功')} (${contentLogData.status_code || 200})`
                  : `${t('失败')} (${contentLogData.status_code || '-'})`}
              </Tag>
              <Tag color='grey'>
                {contentLogData.is_stream ? t('流式') : t('非流式')}
              </Tag>
              <Tag color='violet'>
                {`${contentLogData.username || '-'} (#${contentLogData.user_id})`}
              </Tag>
              {contentLogData.group_name && (
                <Tag color='teal'>{contentLogData.group_name}</Tag>
              )}
              <Tag color='grey'>
                {`Tokens: ${contentLogData.prompt_tokens || 0} / ${contentLogData.completion_tokens || 0}`}
              </Tag>
              {contentLogData.created_at > 0 && (
                <Tag color='grey'>
                  {timestamp2string(contentLogData.created_at)}
                </Tag>
              )}
              {(contentLogData.request_truncated ||
                contentLogData.response_truncated) && (
                <Tag color='orange'>{t('部分内容已按上限截断')}</Tag>
              )}
            </div>

            <div>
              <Space
                align='center'
                style={{
                  marginBottom: 8,
                  width: '100%',
                  justifyContent: 'space-between',
                }}
              >
                <Title heading={6} style={{ margin: 0 }}>
                  {t('请求输入')}
                  {contentLogData.message_count > 0
                    ? ` (${t('共')} ${contentLogData.message_count} ${t('条消息')})`
                    : ''}
                </Title>
                {renderMediaTags(req.media_summary, t)}
              </Space>

              {toolNames.length > 0 && (
                <div style={{ marginBottom: 8 }}>
                  <Space wrap size='tight'>
                    <Text size='small' type='tertiary'>
                      {t('声明工具')}：
                    </Text>
                    {toolNames.map((name) => (
                      <Tag key={name} size='small' color='light-blue'>
                        {name}
                      </Tag>
                    ))}
                  </Space>
                </div>
              )}

              {req.system && (
                <Collapse style={{ marginBottom: 10 }}>
                  <Collapse.Panel
                    header={`${t('系统提示词 (System / Instructions)')} (${req.system.length} ${t('字符')})`}
                    itemKey='system'
                  >
                    <pre style={preStyle}>{req.system}</pre>
                  </Collapse.Panel>
                </Collapse>
              )}

              {messages.length === 0 ? (
                <Text type='tertiary' size='small'>
                  {t('无提取到的对话消息')}
                </Text>
              ) : (
                <div
                  style={{ display: 'flex', flexDirection: 'column', gap: 10 }}
                >
                  {messages.map((msg, idx) => (
                    <div
                      key={idx}
                      style={{
                        border: '1px solid var(--semi-color-border)',
                        borderRadius: 8,
                        padding: '10px 12px',
                      }}
                    >
                      <Space size='tight' style={{ marginBottom: 6 }}>
                        <Tag
                          size='small'
                          color={ROLE_COLORS[msg.role] || 'grey'}
                        >
                          {msg.role || 'unknown'}
                        </Tag>
                        {msg.tool_name && (
                          <Tag size='small' color='amber'>
                            {msg.tool_name}
                          </Tag>
                        )}
                        {msg.truncated && (
                          <Tag size='small' color='orange'>
                            {t('已截断')}
                          </Tag>
                        )}
                      </Space>
                      {msg.reasoning && (
                        <Collapse style={{ marginBottom: 6 }}>
                          <Collapse.Panel
                            header={t('思考过程')}
                            itemKey={`req-r-${idx}`}
                          >
                            <pre style={preStyle}>{msg.reasoning}</pre>
                          </Collapse.Panel>
                        </Collapse>
                      )}
                      {msg.content && (
                        <pre style={preStyle}>{msg.content}</pre>
                      )}
                      {Array.isArray(msg.tool_calls) &&
                        msg.tool_calls.length > 0 && (
                          <div style={{ marginTop: 6 }}>
                            {msg.tool_calls.map((tc, tcIdx) => (
                              <div key={tcIdx} style={{ marginTop: 4 }}>
                                <Tag size='small' color='indigo'>
                                  {`tool_call: ${tc.name || '-'}`}
                                </Tag>
                                {tc.arguments && (
                                  <pre style={{ ...preStyle, marginTop: 4 }}>
                                    {tc.arguments}
                                  </pre>
                                )}
                              </div>
                            ))}
                          </div>
                        )}
                    </div>
                  ))}
                </div>
              )}
            </div>

            <div>
              <Space
                align='center'
                style={{
                  marginBottom: 8,
                  width: '100%',
                  justifyContent: 'space-between',
                }}
              >
                <Space align='center'>
                  <Title heading={6} style={{ margin: 0 }}>
                    {t('模型返回')}
                  </Title>
                  {resp.finish_reason && (
                    <Tag size='small' color='grey'>
                      {`finish: ${resp.finish_reason}`}
                    </Tag>
                  )}
                </Space>
                {renderMediaTags(resp.media_summary, t)}
              </Space>

              {resp.error_message && (
                <Banner
                  type='danger'
                  closeIcon={null}
                  style={{ marginBottom: 8 }}
                  description={resp.error_message}
                />
              )}

              {resp.reasoning && (
                <Collapse style={{ marginBottom: 8 }}>
                  <Collapse.Panel
                    header={`${t('思考过程 (Reasoning / Thinking)')} (${resp.reasoning.length} ${t('字符')})`}
                    itemKey='resp-reasoning'
                  >
                    <pre style={preStyle}>{resp.reasoning}</pre>
                  </Collapse.Panel>
                </Collapse>
              )}

              {resp.text ? (
                <pre style={preStyle}>{resp.text}</pre>
              ) : (
                !resp.error_message &&
                respToolCalls.length === 0 && (
                  <Text type='tertiary' size='small'>
                    {t('无提取到的文本输出')}
                  </Text>
                )
              )}

              {respToolCalls.length > 0 && (
                <div style={{ marginTop: 8 }}>
                  {respToolCalls.map((tc, idx) => (
                    <div key={idx} style={{ marginTop: 6 }}>
                      <Tag size='small' color='indigo'>
                        {`tool_call: ${tc.name || '-'}`}
                      </Tag>
                      {tc.arguments && (
                        <pre style={{ ...preStyle, marginTop: 4 }}>
                          {tc.arguments}
                        </pre>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}
      </Spin>
    </Modal>
  );
};

export default RequestContentLogModal;
