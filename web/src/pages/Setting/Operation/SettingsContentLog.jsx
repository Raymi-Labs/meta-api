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

import React, { useEffect, useRef, useState } from 'react';
import {
  Banner,
  Button,
  Col,
  Collapse,
  DatePicker,
  Form,
  Modal,
  Row,
  Space,
  Spin,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';
import dayjs from 'dayjs';
import { RefreshCw, Save, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  API,
  compareObjects,
  showError,
  showSuccess,
  showWarning,
  timestamp2string,
  toBoolean,
} from '../../../helpers';

const { Text } = Typography;

const DEFAULT_INPUTS = {
  'content_log_setting.enabled': false,
  'content_log_setting.sample_rate': 100,
  'content_log_setting.max_records_per_user_per_day': 50,
  'content_log_setting.max_request_chars': 32768,
  'content_log_setting.max_response_chars': 32768,
  'content_log_setting.retention_days': 14,
  'content_log_setting.record_only_success': true,
  'content_log_setting.include_system_prompt': true,
  'content_log_setting.include_reasoning': true,
  'content_log_setting.include_users': '',
  'content_log_setting.exclude_users': '',
  'content_log_setting.include_groups': '',
  'content_log_setting.exclude_groups': '',
  'content_log_setting.include_models': '',
};

const BOOLEAN_KEYS = new Set([
  'content_log_setting.enabled',
  'content_log_setting.record_only_success',
  'content_log_setting.include_system_prompt',
  'content_log_setting.include_reasoning',
]);

const NUMERIC_RULES = {
  'content_log_setting.sample_rate': { min: 1, max: 100, label: '采样率 (%)' },
  'content_log_setting.max_records_per_user_per_day': {
    min: 0,
    max: 100000,
    label: '单用户每日上限',
  },
  'content_log_setting.max_request_chars': {
    allowUnlimited: true,
    min: 1024,
    max: 262144,
    label: '单条请求最大字符',
  },
  'content_log_setting.max_response_chars': {
    allowUnlimited: true,
    min: 1024,
    max: 262144,
    label: '单条回复最大字符',
  },
  'content_log_setting.retention_days': {
    min: 0,
    max: 365,
    label: '自动保留天数',
  },
};

function validNumber(value, rule) {
  if (rule.allowUnlimited && (value === 0 || value === '0')) return true;
  if (!String(value ?? '').trim()) return false;
  const n = Number(value);
  return Number.isInteger(n) && n >= rule.min && n <= rule.max;
}

function parseOptions(options) {
  const next = { ...DEFAULT_INPUTS };
  for (const key of Object.keys(DEFAULT_INPUTS)) {
    if (!(key in (options || {}))) continue;
    if (BOOLEAN_KEYS.has(key)) {
      next[key] = toBoolean(options[key]);
      continue;
    }
    if (key in NUMERIC_RULES) {
      next[key] = validNumber(options[key], NUMERIC_RULES[key])
        ? Number(options[key])
        : DEFAULT_INPUTS[key];
      continue;
    }
    next[key] = String(options[key] ?? '');
  }
  return next;
}

function storageModeLabel(mode, t) {
  switch (mode) {
    case 'dedicated':
      return t('独立内容日志库 (CONTENT_LOG_SQL_DSN)');
    case 'log_db':
      return t('独立日志库 (LOG_SQL_DSN)');
    default:
      return t('主业务库 (默认)');
  }
}

export default function SettingsContentLog(props) {
  const { t } = useTranslation();
  const formRef = useRef();
  const [loading, setLoading] = useState(false);
  const [statusLoading, setStatusLoading] = useState(false);
  const [cleaning, setCleaning] = useState(false);
  const [inputs, setInputs] = useState(DEFAULT_INPUTS);
  const [savedInputs, setSavedInputs] = useState(DEFAULT_INPUTS);
  const [statusData, setStatusData] = useState(null);
  const [cleanTimestamp, setCleanTimestamp] = useState(
    dayjs().subtract(14, 'day').toDate(),
  );

  const setField = (key) => (value) => {
    setInputs((current) => ({ ...current, [key]: value }));
  };

  const refreshStatus = async (manual = false) => {
    try {
      setStatusLoading(true);
      const url = manual
        ? '/api/log/content/status?reconnect=1'
        : '/api/log/content/status';
      const res = await API.get(url, {
        disableDuplicate: true,
      });
      const { success, message, data } = res.data;
      if (!success) {
        showError(t(message || '刷新内容日志状态失败'));
        return;
      }
      setStatusData(data || null);
    } catch {
      showError(t('刷新内容日志状态失败'));
    } finally {
      setStatusLoading(false);
    }
  };

  useEffect(() => {
    const parsed = parseOptions(props.options);
    setInputs(parsed);
    setSavedInputs(structuredClone(parsed));
    formRef.current?.setValues(parsed);
  }, [props.options]);

  useEffect(() => {
    refreshStatus();
  }, []);

  const settingsReady = Object.keys(DEFAULT_INPUTS).every(
    (key) => props.options?.[key] != null,
  );

  const onSubmit = async () => {
    if (!settingsReady || loading) return;
    const changed = compareObjects(inputs, savedInputs);
    if (!changed.length) {
      showWarning(t('你似乎并没有修改什么'));
      return;
    }

    for (const [key, rule] of Object.entries(NUMERIC_RULES)) {
      if (!validNumber(inputs[key], rule)) {
        const range = t('{{label}} 必须在 {{min}} - {{max}} 之间', {
          label: t(rule.label),
          min: rule.min,
          max: rule.max,
        });
        showError(
          rule.allowUnlimited ? `${range} · ${t('0 表示不限')}` : range,
        );
        return;
      }
    }

    setLoading(true);
    try {
      const fields = Object.fromEntries(
        Object.keys(DEFAULT_INPUTS).map((key) => [
          key,
          String(inputs[key] ?? ''),
        ]),
      );
      const { data } = await API.put('/api/option/', {
        key: 'content_log_setting.bundle',
        value: JSON.stringify(fields),
      });
      if (!data?.success) {
        showError(data?.message || t('保存失败，请重试'));
        return;
      }
      showSuccess(t('内容日志设置已保存'));
      await props.refresh();
      await refreshStatus();
    } catch {
      showError(t('保存失败，请重试'));
    } finally {
      setLoading(false);
    }
  };

  const onCleanHistory = () => {
    if (!cleanTimestamp) {
      showError(t('请选择清理截止时间'));
      return;
    }
    const targetDate = dayjs(cleanTimestamp);
    const targetTime = targetDate.format('YYYY-MM-DD HH:mm:ss');
    Modal.confirm({
      title: t('确认清理历史请求内容日志'),
      content: (
        <div style={{ lineHeight: 1.7 }}>
          <p>
            {t('将永久删除')}{' '}
            <Text strong type='danger'>
              {targetTime}
            </Text>{' '}
            {t('之前的所有请求/返回内容记录（不影响常规计费使用日志）。')}
          </p>
          <p>
            <Text type='danger'>{t('此操作不可恢复，请确认后再继续。')}</Text>
          </p>
        </div>
      ),
      okText: t('确认清理'),
      cancelText: t('取消'),
      okType: 'danger',
      onOk: async () => {
        try {
          setCleaning(true);
          const ts = Math.floor(targetDate.valueOf() / 1000);
          const res = await API.delete(
            `/api/log/content/?target_timestamp=${ts}`,
          );
          const { success, message, data } = res.data;
          if (!success) {
            showError(message || t('清理历史内容日志失败'));
            return;
          }
          showSuccess(`${data} ${t('条内容日志已清理')}`);
          await refreshStatus();
        } catch {
          showError(t('清理历史内容日志失败'));
        } finally {
          setCleaning(false);
        }
      },
    });
  };

  const dbStatus = statusData?.db;
  const writerStats = statusData?.writer;

  return (
    <Spin spinning={loading}>
      <Form
        values={inputs}
        getFormApi={(api) => (formRef.current = api)}
        style={{ marginBottom: 8 }}
      >
        <Form.Section text={t('请求与模型返回内容记录（用于用户打标签）')}>
          <div style={{ marginBottom: 14 }}>
            <Banner
              type={
                dbStatus
                  ? dbStatus.connected
                    ? dbStatus.storage_mode === 'dedicated'
                      ? 'success'
                      : 'info'
                    : 'warning'
                  : 'info'
              }
              closeIcon={null}
              description={
                <div
                  style={{
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 6,
                  }}
                >
                  <Space wrap align='center'>
                    <Text strong>{t('存储位置')}：</Text>
                    <Tag
                      color={
                        dbStatus?.storage_mode === 'dedicated'
                          ? 'green'
                          : 'blue'
                      }
                    >
                      {storageModeLabel(dbStatus?.storage_mode, t)}
                    </Tag>
                    {dbStatus?.dialect && (
                      <Tag color='grey'>{dbStatus.dialect}</Tag>
                    )}
                    {dbStatus && (
                      <Tag color={dbStatus.connected ? 'green' : 'red'}>
                        {dbStatus.connected
                          ? t('连接正常')
                          : t('连接异常（已降级，不影响主业务）')}
                      </Tag>
                    )}
                    <Button
                      size='small'
                      theme='borderless'
                      icon={<RefreshCw size={14} />}
                      loading={statusLoading}
                      onClick={() => refreshStatus(true)}
                    >
                      {t('刷新状态')}
                    </Button>
                  </Space>
                  {dbStatus && (
                    <Space wrap size='medium'>
                      <Text size='small' type='secondary'>
                        {t('已存记录')}：{dbStatus.total_rows ?? 0}
                      </Text>
                      {dbStatus.oldest_created_at > 0 && (
                        <Text size='small' type='secondary'>
                          {t('最早记录')}：
                          {timestamp2string(dbStatus.oldest_created_at)}
                        </Text>
                      )}
                      {dbStatus.newest_created_at > 0 && (
                        <Text size='small' type='secondary'>
                          {t('最新记录')}：
                          {timestamp2string(dbStatus.newest_created_at)}
                        </Text>
                      )}
                      {writerStats && (
                        <Text size='small' type='secondary'>
                          {t('本节点异步队列')}：
                          {`${writerStats.queue_len}/${writerStats.queue_cap} · ${t('已写')} ${writerStats.written_total} · ${t('丢弃')} ${writerStats.dropped_total} · ${t('失败')} ${writerStats.failed_total}`}
                        </Text>
                      )}
                    </Space>
                  )}
                  {dbStatus?.last_error && (
                    <Text size='small' type='danger'>
                      {t('最近错误')}：{dbStatus.last_error}
                    </Text>
                  )}
                  <Text size='small' type='tertiary'>
                    {t(
                      '设置 CONTENT_LOG_SQL_DSN 可将对话正文存入独立数据库，节省业务服务器磁盘空间。网页后台不提供正文查看或导出入口。通过 API 读取或导出正文仍需 log.content_read 权限。',
                    )}
                  </Text>
                </div>
              }
            />
          </div>

          <Row gutter={16}>
            <Col xs={24} sm={12} md={6}>
              <Form.Switch
                field='content_log_setting.enabled'
                label={t('启用请求/返回内容记录')}
                extraText={t(
                  '覆盖 Chat / Messages / Responses / Gemini，自动剥离 base64 并拼接流式回复。',
                )}
                checkedText='｜'
                uncheckedText='〇'
                onChange={setField('content_log_setting.enabled')}
              />
            </Col>
            <Col xs={24} sm={12} md={6}>
              <Form.Switch
                field='content_log_setting.record_only_success'
                label={t('仅记录成功请求')}
                extraText={t('关闭后失败请求也会记录用户输入与错误摘要。')}
                checkedText='｜'
                uncheckedText='〇'
                onChange={setField('content_log_setting.record_only_success')}
              />
            </Col>
            <Col xs={24} sm={12} md={6}>
              <Form.Switch
                field='content_log_setting.include_system_prompt'
                label={t('记录系统提示词')}
                extraText={
                  Number(inputs['content_log_setting.max_request_chars']) === 0
                    ? 'system / instructions'
                    : t(
                        '保留 system / instructions（自动限长，便于识别客户端类型）。',
                      )
                }
                checkedText='｜'
                uncheckedText='〇'
                onChange={setField('content_log_setting.include_system_prompt')}
              />
            </Col>
            <Col xs={24} sm={12} md={6}>
              <Form.Switch
                field='content_log_setting.include_reasoning'
                label={t('记录思考过程')}
                extraText={t(
                  '记录 reasoning / thinking 片段；关闭可显著降低存储体积。',
                )}
                checkedText='｜'
                uncheckedText='〇'
                onChange={setField('content_log_setting.include_reasoning')}
              />
            </Col>
          </Row>

          <Row gutter={16}>
            <Col xs={24} sm={12} md={8} lg={4}>
              <Form.InputNumber
                field='content_log_setting.sample_rate'
                label={t('采样率 (%)')}
                min={1}
                max={100}
                step={1}
                extraText={t('1-100，默认 100')}
                onChange={setField('content_log_setting.sample_rate')}
                style={{ width: '100%' }}
              />
            </Col>
            <Col xs={24} sm={12} md={8} lg={5}>
              <Form.InputNumber
                field='content_log_setting.max_records_per_user_per_day'
                label={t('单用户每日上限')}
                min={0}
                max={100000}
                step={10}
                extraText={t(
                  '按 UTC 日计数，0 表示不限；推荐 20-100 用于打标签',
                )}
                onChange={setField(
                  'content_log_setting.max_records_per_user_per_day',
                )}
                style={{ width: '100%' }}
              />
            </Col>
            <Col xs={24} sm={12} md={8} lg={5}>
              <Form.InputNumber
                field='content_log_setting.retention_days'
                label={t('自动保留天数')}
                min={0}
                max={365}
                step={1}
                extraText={t('0 关闭自动清理，主节点每小时巡检清理过期内容')}
                onChange={setField('content_log_setting.retention_days')}
                style={{ width: '100%' }}
              />
            </Col>
            <Col xs={24} sm={12} md={12} lg={5}>
              <Form.InputNumber
                field='content_log_setting.max_request_chars'
                label={t('单条请求最大字符')}
                min={0}
                max={262144}
                step={4096}
                extraText={`${t('0 表示不限')} · 1024–262144`}
                onChange={setField('content_log_setting.max_request_chars')}
                style={{ width: '100%' }}
              />
            </Col>
            <Col xs={24} sm={12} md={12} lg={5}>
              <Form.InputNumber
                field='content_log_setting.max_response_chars'
                label={t('单条回复最大字符')}
                min={0}
                max={262144}
                step={4096}
                extraText={`${t('0 表示不限')} · 1024–262144`}
                onChange={setField('content_log_setting.max_response_chars')}
                style={{ width: '100%' }}
              />
            </Col>
          </Row>

          <Collapse
            style={{ marginBottom: 14, marginTop: 4 }}
            defaultActiveKey={[]}
          >
            <Collapse.Panel
              header={t('高级范围过滤（按用户、分组、模型白名单/黑名单）')}
              itemKey='filters'
            >
              <Row gutter={16}>
                <Col xs={24} md={12}>
                  <Form.TextArea
                    field='content_log_setting.include_users'
                    label={t('仅记录指定用户')}
                    placeholder={t(
                      '用户 ID 或用户名，逗号或换行分隔；留空表示所有用户',
                    )}
                    autosize={{ minRows: 2, maxRows: 4 }}
                    onChange={setField('content_log_setting.include_users')}
                  />
                </Col>
                <Col xs={24} md={12}>
                  <Form.TextArea
                    field='content_log_setting.exclude_users'
                    label={t('排除指定用户')}
                    placeholder={t(
                      '不记录这些用户 ID 或用户名，逗号或换行分隔',
                    )}
                    autosize={{ minRows: 2, maxRows: 4 }}
                    onChange={setField('content_log_setting.exclude_users')}
                  />
                </Col>
                <Col xs={24} md={8}>
                  <Form.Input
                    field='content_log_setting.include_groups'
                    label={t('仅记录指定分组')}
                    placeholder={t('逗号分隔，留空表示全部分组')}
                    onChange={setField('content_log_setting.include_groups')}
                  />
                </Col>
                <Col xs={24} md={8}>
                  <Form.Input
                    field='content_log_setting.exclude_groups'
                    label={t('排除指定分组')}
                    placeholder={t('逗号分隔，例如 internal')}
                    onChange={setField('content_log_setting.exclude_groups')}
                  />
                </Col>
                <Col xs={24} md={8}>
                  <Form.Input
                    field='content_log_setting.include_models'
                    label={t('仅记录指定模型')}
                    placeholder={t('精确名或末尾 * 前缀，如 claude-*, gpt-5*')}
                    onChange={setField('content_log_setting.include_models')}
                  />
                </Col>
              </Row>
            </Collapse.Panel>
          </Collapse>

          <Row gutter={16} type='flex' justify='space-between' align='bottom'>
            <Col xs={24} md={10}>
              <Button
                theme='solid'
                icon={<Save size={15} />}
                onClick={onSubmit}
                disabled={!settingsReady}
                loading={loading}
              >
                {t('保存内容日志设置')}
              </Button>
            </Col>
            <Col xs={24} md={14}>
              <div
                style={{
                  display: 'flex',
                  flexWrap: 'wrap',
                  gap: 8,
                  justifyContent: 'flex-end',
                  alignItems: 'center',
                }}
              >
                <Text size='small' type='secondary'>
                  {t('手动清理早于')}：
                </Text>
                <DatePicker
                  type='dateTime'
                  value={cleanTimestamp}
                  onChange={(value) => setCleanTimestamp(value)}
                  inputReadOnly
                />
                <Button
                  type='danger'
                  theme='light'
                  icon={<Trash2 size={14} />}
                  loading={cleaning}
                  onClick={onCleanHistory}
                >
                  {t('清理历史内容日志')}
                </Button>
              </div>
            </Col>
          </Row>
        </Form.Section>
      </Form>
    </Spin>
  );
}
