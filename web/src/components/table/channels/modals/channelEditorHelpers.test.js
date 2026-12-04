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
  getChannelEditorDisclosureState,
  getTagEditorDisclosureState,
} from './editor/channelEditorHelpers.js';

describe('channel editor disclosure state', () => {
  test('keeps a new channel collapsed when it only has defaults', () => {
    expect(
      getChannelEditorDisclosureState({
        groups: [],
        auto_ban: 1,
        nonstream_response_header_timeout_sec: 0,
        stream_response_header_timeout_sec: 0,
        proxy: '',
        model_mapping: '',
        header_override: '',
        param_override: '',
        status_code_mapping: '',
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

  test('opens the matching sections for saved mappings, limits, and timeouts', () => {
    const state = getChannelEditorDisclosureState({
      model_mapping: '{"alias":"upstream"}',
      header_override: '{"X-Client":"gateway"}',
      groups: ['default'],
      priority: 10,
      auto_ban: 1,
      stream_response_header_timeout_sec: 180,
      nonstream_response_header_timeout_sec: 0,
      proxy: 'socks5://proxy.example:1080',
      future_extension: { keep: true },
    });

    expect(state.mapping).toBe(true);
    expect(state.mappingCount).toBe(2);
    expect(state.advanced).toBe(true);
    expect(state.extra).toBe(true);
    expect(state.extraCount).toBe(2);
  });

  test('keeps the response header waits independent', () => {
    const streamOnly = getChannelEditorDisclosureState({
      stream_response_header_timeout_sec: 300,
      nonstream_response_header_timeout_sec: 0,
    });
    const nonstreamOnly = getChannelEditorDisclosureState({
      stream_response_header_timeout_sec: 0,
      nonstream_response_header_timeout_sec: 90,
    });

    expect(streamOnly.extra).toBe(true);
    expect(streamOnly.extraCount).toBe(1);
    expect(nonstreamOnly.extra).toBe(true);
    expect(nonstreamOnly.extraCount).toBe(1);
  });

  test('opens loaded tag models and quota policy', () => {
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
      quotaSummary: '周期配额 · 已配置 2 项',
    });
  });
});
