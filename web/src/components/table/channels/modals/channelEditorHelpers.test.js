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

import { describe, expect, test } from 'bun:test';
import {
  CAPABILITY_MODE_OPTIONS,
  getChannelEditorDisclosureState,
  getTagEditorDisclosureState,
} from './editor/channelEditorHelpers.js';

const emptyChannel = {
  auto_ban: 1,
  model_mapping: '',
  param_override: '',
  header_override: '',
  status_code_mapping: '',
  quota_policy_enabled: false,
  quota_policy_quota_limit: 0,
  quota_policy_count_limit: 0,
};

describe('channel editor disclosure state', () => {
  test('keeps a new channel collapsed when it only has defaults', () => {
    expect(
      getChannelEditorDisclosureState({
        ...emptyChannel,
        groups: [],
        nonstream_response_header_timeout_sec: 0,
        stream_response_header_timeout_sec: 0,
        claude_thinking_signature_heal_mode: 'inherit',
        proxy: '',
      }),
    ).toMatchObject({
      mapping: false,
      advanced: false,
      quota: false,
      extra: false,
      mappingCount: 0,
      advancedCount: 0,
      extraCount: 0,
    });
  });

  test('keeps model mapping isolated from advanced overrides', () => {
    const state = getChannelEditorDisclosureState({
      ...emptyChannel,
      model_mapping: '{"alias":"upstream"}',
    });
    expect(state).toMatchObject({
      mapping: true,
      mappingCount: 1,
      advanced: false,
      extra: false,
    });
  });

  test.each([
    ['parameter overrides', { param_override: '{"temperature":0}' }],
    ['header overrides', { header_override: '{"X-Client":"gateway"}' }],
    ['status code mappings', { status_code_mapping: '{"400":"500"}' }],
    ['chat stream options', { chat_stream_options_mode: 'enabled' }],
    ['paid service tiers', { paid_service_tiers_json: '{"priority":1}' }],
    ['store control', { disable_store: true }],
    ['safety identifier control', { allow_safety_identifier: true }],
    ['include obfuscation control', { allow_include_obfuscation: true }],
    ['service tier control', { allow_service_tier: true }],
    ['inference geography control', { allow_inference_geo: true }],
    [
      'upstream model update check',
      { upstream_model_update_check_enabled: true },
    ],
    [
      'upstream model auto sync',
      { upstream_model_update_auto_sync_enabled: true },
    ],
    [
      'ignored upstream models',
      { upstream_model_update_ignored_models: 'old-model' },
    ],
  ])('assigns %s only to advanced settings', (_label, configured) => {
    const state = getChannelEditorDisclosureState({
      ...emptyChannel,
      ...configured,
    });
    expect(state.advanced).toBe(true);
    expect(state.mapping).toBe(false);
    expect(state.extra).toBe(false);
  });

  test.each([
    ['client restriction mode', { client_restriction_mode: 'allowlist' }],
    ['client restriction list', { client_restriction_clients: ['codex-cli'] }],
    ['upstream capacity', { upstream_capacity: { enabled: true } }],
    [
      'disabled Claude incremental cache',
      { claude_incremental_cache_enabled: false },
    ],
    [
      'disabled Claude thinking signature heal mode',
      { claude_thinking_signature_heal_mode: 'disabled' },
    ],
    [
      'enabled Claude thinking signature heal mode',
      { claude_thinking_signature_heal_mode: 'enabled' },
    ],
  ])('assigns %s only to extra settings', (_label, configured) => {
    const state = getChannelEditorDisclosureState({
      ...emptyChannel,
      ...configured,
    });
    expect(state.extra).toBe(true);
    expect(state.mapping).toBe(false);
    expect(state.advanced).toBe(false);
  });

  test('counts the CRS platform only with a selected site', () => {
    expect(
      getChannelEditorDisclosureState({
        ...emptyChannel,
        crs_platform: 'openai',
      }).extra,
    ).toBe(false);
    expect(
      getChannelEditorDisclosureState({
        ...emptyChannel,
        crs_site_id: 7,
        crs_platform: 'openai',
      }).extra,
    ).toBe(true);
  });

  test('keeps stream and nonstream response waits in extra settings', () => {
    const streamOnly = getChannelEditorDisclosureState({
      ...emptyChannel,
      stream_response_header_timeout_sec: 300,
      nonstream_response_header_timeout_sec: 0,
    });
    const nonstreamOnly = getChannelEditorDisclosureState({
      ...emptyChannel,
      stream_response_header_timeout_sec: 0,
      nonstream_response_header_timeout_sec: 90,
    });

    expect(streamOnly.extra).toBe(true);
    expect(streamOnly.extraCount).toBe(1);
    expect(nonstreamOnly.extra).toBe(true);
    expect(nonstreamOnly.extraCount).toBe(1);
  });

  test('localizes summaries and retains a source-language fallback', () => {
    const state = getChannelEditorDisclosureState(
      { ...emptyChannel, model_mapping: '{"alias":"upstream"}' },
      (key, options) =>
        key === '已配置 {{configuredCount}} 项'
          ? `${options.configuredCount} configured`
          : `translated:${key}`,
    );
    expect(state.mappingSummary).toBe('translated:模型重定向 · 1 configured');
    expect(getChannelEditorDisclosureState(emptyChannel).mappingSummary).toBe(
      '模型重定向 · 未配置',
    );
  });
});

describe('tag editor disclosure state', () => {
  test('opens loaded tag models and configured quota policy', () => {
    expect(
      getTagEditorDisclosureState(
        {
          models: ['gpt-4.1', 'claude-3.7'],
          model_mapping: '{"alias":"gpt-4.1"}',
        },
        { enabled: true, quota_limit: 100, count_limit: 0 },
      ),
    ).toMatchObject({
      model: true,
      advanced: false,
      quota: true,
      modelSummary: '模型配置 · 已配置 3 项',
      quotaSummary: '已配置 2 项',
    });
  });

  test('does not open for a historical disabled zero-limit quota policy', () => {
    expect(
      getTagEditorDisclosureState(
        {
          quota_policy_enabled: false,
          quota_policy_quota_limit: 0,
          quota_policy_count_limit: 0,
        },
        { enabled: false, quota_limit: 0, count_limit: 0 },
      ),
    ).toMatchObject({
      quota: false,
      quotaSummary: '未配置',
    });
  });

  test('uses live quota form values before the loaded policy fallback', () => {
    const original = { enabled: true, quota_limit: 100, count_limit: 5 };
    const defaults = getTagEditorDisclosureState(
      {
        quota_policy_enabled: false,
        quota_policy_quota_limit: 0,
        quota_policy_count_limit: 0,
      },
      original,
    );
    expect(defaults).toMatchObject({
      quota: false,
      quotaSummary: '未配置',
    });

    const enabled = getTagEditorDisclosureState(
      {
        quota_policy_enabled: true,
        quota_policy_quota_limit: 0,
        quota_policy_count_limit: 0,
      },
      original,
    );
    expect(enabled).toMatchObject({
      quota: true,
      quotaSummary: '已配置 1 项',
    });

    const limitEntered = getTagEditorDisclosureState(
      {
        quota_policy_enabled: false,
        quota_policy_quota_limit: 12.5,
        quota_policy_count_limit: 0,
      },
      original,
    );
    expect(limitEntered).toMatchObject({
      quota: true,
      quotaSummary: '已配置 1 项',
    });

    const enabledWithLimit = getTagEditorDisclosureState(
      {
        quota_policy_enabled: true,
        quota_policy_quota_limit: 12.5,
        quota_policy_count_limit: 3,
      },
      original,
    );
    expect(enabledWithLimit.quotaSummary).toBe('已配置 3 项');
  });

  test('localizes tag quota summaries', () => {
    const state = getTagEditorDisclosureState(
      { quota_policy_enabled: true },
      null,
      (key, options) =>
        key === '已配置 {{configuredCount}} 项'
          ? `${options.configuredCount} configured`
          : `translated:${key}`,
    );
    expect(state.quotaSummary).toBe('1 configured');
  });
});

test('translates every Claude heal mode in all site languages', async () => {
  const locales = new URL('../../../../i18n/locales/', import.meta.url);
  const files = Array.from(new Bun.Glob('*.json').scanSync(locales.pathname));
  expect(files.length).toBeGreaterThanOrEqual(17);
  for (const file of files) {
    const { translation } = await Bun.file(new URL(file, locales)).json();
    for (const { label } of CAPABILITY_MODE_OPTIONS) {
      expect(translation[label]?.trim()).toBeTruthy();
    }
  }
});
