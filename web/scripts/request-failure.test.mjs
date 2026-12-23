import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  getRequestFailureDetails,
  buildRequestFailureReport,
  getChatBudgetDetails,
} from '../src/helpers/requestFailure.js';
import { SUPPORTED_LOCALES } from '../src/helpers/localeNormalize.js';
const t = (text) => text;
test('HTTP 200 stream failure includes diagnosis without private diagnostics', () => {
  const log = {
    type: 5,
    request_id: 'req-123',
    model_name: 'claude-opus-5',
    created_at: 100,
    other: JSON.stringify({
      request_failure: true,
      http_status: 200,
      status_code: 400,
      failure_reason: '请求被内容安全策略拒绝',
      failure_hint: '请调整请求内容',
      latency_ms: 1554,
      retry_after_seconds: 3,
      admin_info: { error_message: 'private-key', upstream: 'private-url' },
    }),
  };
  const report = buildRequestFailureReport(log, t);
  assert.match(report, /req-123/);
  assert.match(report, /HTTP 状态码: 200/);
  assert.match(report, /失败状态码: 400/);
  assert.match(report, /流内错误/);
  assert.match(report, /1554 ms/);
  assert.match(report, /Retry-After: 3 s/);
  assert.match(report, /消费或退款/);
  assert.doesNotMatch(report, /private/);
});
test('legacy errors are readable and successful usage has no failure panel', () => {
  const details = getRequestFailureDetails(
    { type: 5, content: 'private legacy error', other: '{bad' },
    t,
  );
  assert.ok(details.length > 0);
  assert.match(JSON.stringify(details), /不能据此判断最终调用结果/);
  assert.doesNotMatch(JSON.stringify(details), /private/);
  assert.deepEqual(getRequestFailureDetails({ type: 2 }, t), []);
});

test('failure diagnoses translate in every supported locale without exposing adjustment attempts', () => {
  const diagnoses = [
    [
      '错误：服务器内部错误，请联系管理员！',
      '请稍后重试；仍失败时复制排查信息并联系管理员。',
    ],
    [
      '上游拒绝了 max_tokens 参数',
      '此模型在 Chat Completions 中使用 max_completion_tokens。若已使用该字段，请携带请求 ID 联系管理员核对渠道。',
    ],
    [
      '对话历史缺少思考内容',
      '请完整回传历史思考内容，或新建会话、关闭思考模式后重试；若仍失败，请携带请求 ID 联系管理员。',
    ],
    [
      '当前令牌可用范围内未找到该模型',
      '请使用同一令牌查询 /v1/models，核对模型名称、令牌分组及渠道限制。',
    ],
    ...['temperature', 'top_p', 'top_k'].map((parameter) => [
      '上游模型不支持当前采样参数',
      `请关闭客户端自定义 ${parameter} 参数后重试；若仍失败，请携带请求 ID 联系管理员。`,
    ]),
    ['当前模型服务暂不可用', '请稍后重试或选择其他可用模型、分组。'],
    [
      '请求传输中断，服务器未收到完整请求',
      '请检查网络连接和代理设置，确认请求未被取消后重试。',
    ],
    [
      '模型服务暂时过载',
      '请稍后重试。如果已经收到部分内容，请先检查结果，避免重复提交。',
    ],
  ];
  assert.ok(SUPPORTED_LOCALES.length > 0);
  for (const locale of SUPPORTED_LOCALES) {
    const { translation } = JSON.parse(
      readFileSync(
        new URL(`../src/i18n/locales/${locale}.json`, import.meta.url),
      ),
    );
    for (const [reason, hint] of diagnoses) {
      assert.ok(translation[reason], `${locale}: ${reason}`);
      assert.ok(translation[hint], `${locale}: ${hint}`);
      const report = buildRequestFailureReport(
        {
          type: 5,
          created_at: 100,
          request_id: 'diagnosis-fixture',
          other: JSON.stringify({
            request_failure: true,
            failure_reason: reason,
            failure_hint: hint,
            admin_info: {
              attempts: [
                {
                  adjustment: 'private-adjustment',
                  upstream: 'private-provider',
                },
              ],
            },
          }),
        },
        (key) => translation[key] || key,
      );
      assert.ok(report.includes(translation[reason]));
      assert.ok(report.includes(translation[hint]));
      assert.doesNotMatch(report, /private-/);
    }
  }
});

test('admin reports identify early rejections without exposing credentials or diagnostics', () => {
  const log = {
    type: 5,
    created_at: 100,
    user_id: 6175,
    username: '',
    token_id: 27364,
    token_name: 'fixture-token',
    key: 'sk-private-key',
    ip: 'private-ip',
    other: JSON.stringify({
      admin_info: { error_message: 'private-diagnostic' },
    }),
  };
  const report = buildRequestFailureReport(log, t, true);
  assert.match(report, /用户: ID: 6175/);
  assert.match(report, /用户 ID: 6175/);
  assert.match(report, /令牌名称: fixture-token/);
  assert.match(report, /令牌 ID: 27364/);
  assert.doesNotMatch(report, /private/);
  assert.doesNotMatch(
    buildRequestFailureReport(log, t),
    /6175|27364|fixture-token|private/,
  );
  assert.match(
    buildRequestFailureReport({ ...log, username: 'known-user' }, t, true),
    /用户: known-user/,
  );
});

test('missing log identity has a readable fallback', async () => {
  const { getRequestLogUserLabel } = await import(
    '../src/helpers/requestFailure.js'
  );
  assert.equal(getRequestLogUserLabel({ user_id: 973 }), 'ID: 973');
  assert.equal(
    getRequestLogUserLabel({ user_id: 973, username: 'owner' }),
    'owner',
  );
  assert.equal(getRequestLogUserLabel({}), '-');
});

test('quota reasons distinguish request size and active holds in every locale', () => {
  const keys = [
    '本次请求预估费用超过可用额度',
    '余额尚未用尽；请缩短上下文、降低输出上限或补充相应额度。该拒绝不会自动禁用令牌。',
    '其他在途请求暂时占用额度',
    '请等待在途请求结束后重试，避免立即重复发送；该拒绝不会自动禁用令牌。',
  ];
  for (const locale of [
    'zh-CN',
    'zh-TW',
    'en',
    'ja',
    'ko',
    'fr',
    'de',
    'es',
    'pt',
    'it',
    'nl',
    'ru',
    'uk',
    'pl',
    'bg',
    'vi',
    'tr',
  ]) {
    const { translation } = JSON.parse(
      readFileSync(
        new URL(`../src/i18n/locales/${locale}.json`, import.meta.url),
      ),
    );
    for (const key of keys) assert.ok(translation[key], `${locale}: ${key}`);
    const record = {
      type: 5,
      created_at: 100,
      other: JSON.stringify({
        request_failure: true,
        failure_reason: keys[0],
        failure_hint: keys[1],
        admin_info: {
          preconsume: {
            estimated_quota: 536742306,
            policy: 'bounded_chat_wallet',
          },
        },
      }),
    };
    const report = buildRequestFailureReport(
      record,
      (key) => translation[key] || key,
    );
    assert.ok(report.includes(translation[keys[0]]));
    assert.ok(report.includes(translation[keys[1]]));
    assert.doesNotMatch(report, /536742306|bounded_chat_wallet/);
  }
});

test('cancellation detail preserves false, unknown and duration without inferring cause', async () => {
  const { getCancellationDetails } = await import(
    '../src/helpers/requestFailure.js'
  );
  assert.deepEqual(getCancellationDetails({}, t), []);
  for (const [phase, started, expected] of [
    ['waiting_headers', false, '等待上游响应头时断开'],
    ['waiting_body', false, '上游响应头已到，正文尚未到达时断开'],
    ['receiving_body', true, '接收上游正文期间断开'],
    ['unknown', null, '未观测到断开阶段'],
  ]) {
    const other = {
      failure_class: 'client_canceled',
      admin_info: {
        cancellation: {
          duration_ms: 45000,
          phase,
          upstream_response_started: started,
        },
      },
    };
    const details = getCancellationDetails(other, t);
    assert.equal(details[0].value, expected);
    assert.equal(details[1].value, '45000 ms');
    assert.equal(
      details[2].value,
      started === null ? '未知' : started ? '是' : '否',
    );
    const report = buildRequestFailureReport(
      { type: 5, created_at: 100, other: JSON.stringify(other) },
      t,
      true,
    );
    assert.doesNotMatch(report, /断开阶段|上游正文/);
  }
});

test('delivery diagnostics keep unknown separate from zero and stay out of reports', async () => {
  const { getCancellationDetails } = await import(
    '../src/helpers/requestFailure.js'
  );
  const other = {
    failure_class: 'client_canceled',
    admin_info: {
      cancellation: {
        phase: 'receiving_body',
        delivery: {
          observed: true,
          heartbeats: 2,
          effective_frames: 0,
          first_heartbeat_ms: 1000,
          first_effective_ms: null,
          last_effective_ago_ms: null,
          write_failed: false,
        },
      },
    },
  };
  const details = getCancellationDetails(other, t);
  assert.ok(
    details.some((d) => d.key === '已写出有效内容帧' && d.value === '0'),
  );
  assert.ok(!details.some((d) => d.key === '首次有效内容耗时'));
  assert.doesNotMatch(
    buildRequestFailureReport(
      { type: 5, created_at: 100, other: JSON.stringify(other) },
      t,
      true,
    ),
    /保活次数|有效内容|delivery/,
  );
  other.admin_info.cancellation.delivery.observed = false;
  assert.ok(
    getCancellationDetails(other, t).some(
      (d) => d.key === '下游交付观测' && d.value === '未知',
    ),
  );
  assert.ok(
    !getCancellationDetails(other, t).some((d) => d.key === '已写出有效内容帧'),
  );
});

test('chat budget evidence is admin-only, distinguish absent fields and unknown fields', () => {
  const other = {
    request_failure: true,
    admin_info: {
      upstream: {
        output_budget: {
          protocol: 'chat/completions',
          model: 'channel-private-model',
          inbound_fields: [],
          outbound_fields: null,
          passthrough: false,
        },
      },
    },
  };
  assert.deepEqual(getChatBudgetDetails({}, t), []);
  assert.equal(
    getChatBudgetDetails(other, t)[0].value,
    '无 → 未知 · chat/completions · channel-private-model',
  );
  other.admin_info.upstream.output_budget.passthrough = true;
  assert.match(getChatBudgetDetails(other, t)[0].value, /透传请求体/);
  const log = { type: 5, created_at: 100, other: JSON.stringify(other) };
  for (const admin of [false, true])
    assert.doesNotMatch(
      buildRequestFailureReport(log, t, admin),
      /channel-private-model|output_budget/,
    );
});
