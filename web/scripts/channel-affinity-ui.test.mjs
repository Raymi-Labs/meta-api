import { beforeAll, describe, expect, mock, test } from 'bun:test';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import {
  CHANNEL_AFFINITY_RULE_TEMPLATES,
  CHANNEL_AFFINITY_SETTING_TEMPLATES,
} from '../src/constants/channel-affinity-template.constants.js';

const Presentation = ({ children }) =>
  React.createElement(React.Fragment, null, children);
mock.module('@douyinfe/semi-ui', () => ({
  Typography: { Text: Presentation },
}));

let renderRouteDecisionContent;
beforeAll(async () => {
  ({ renderRouteDecisionContent } = await import(
    '../src/components/table/usage-logs/routeDecision.jsx'
  ));
});

describe('channel affinity frontend templates and diagnostics', () => {
  test('codex and claude templates include header and prompt_prefix sources', () => {
    expect(CHANNEL_AFFINITY_RULE_TEMPLATES.codexCli.key_sources).toContainEqual(
      {
        type: 'header',
        key: 'Session_id',
      },
    );
    expect(CHANNEL_AFFINITY_RULE_TEMPLATES.codexCli.key_sources).toContainEqual(
      {
        type: 'prompt_prefix',
      },
    );
    expect(
      CHANNEL_AFFINITY_RULE_TEMPLATES.claudeCli.key_sources,
    ).toContainEqual({
      type: 'header',
      key: 'X-Claude-Code-Session-Id',
    });
    expect(
      CHANNEL_AFFINITY_RULE_TEMPLATES.claudeCli.key_sources,
    ).toContainEqual({
      type: 'prompt_prefix',
    });
  });

  test('settings use the same sources without changing upstream headers', () => {
    for (const [name, cli] of [
      ['codex', 'codexCli'],
      ['claudeCode', 'claudeCli'],
    ]) {
      const template = CHANNEL_AFFINITY_SETTING_TEMPLATES[name];
      expect(template.key_sources).toEqual(
        CHANNEL_AFFINITY_RULE_TEMPLATES[cli].key_sources,
      );
      expect(template.param_override_template).toBeUndefined();
    }
  });

  test('renderRouteDecisionContent shows affinity miss reason only when affinity did not hit', () => {
    const t = (key) => key;
    const missHtml = renderToStaticMarkup(
      renderRouteDecisionContent(
        { channel: 12, channel_name: 'backup', group: 'default', type: 2 },
        {
          admin_info: {
            channel_affinity_miss: {
              reason: 'capacity_degraded',
              bound_channel_id: 7,
              rule_name: 'claude code trace',
              key_source: 'header',
              key_key: 'X-Claude-Code-Session-Id',
            },
          },
        },
        t,
      ),
    );
    expect(missHtml).toContain('亲和未命中原因');
    expect(missHtml).toContain('原亲和渠道满载已降级换渠');
    expect(missHtml).toContain('#7');
    expect(missHtml).toContain('claude code trace');
    expect(missHtml).toContain('header:X-Claude-Code-Session-Id');

    const hitHtml = renderToStaticMarkup(
      renderRouteDecisionContent(
        { channel: 7, channel_name: 'primary', group: 'default', type: 2 },
        {
          admin_info: {
            channel_affinity: {
              rule_name: 'claude code trace',
              using_group: 'auto',
              selected_group: 'primary',
            },
            channel_affinity_miss: {
              reason: 'cache_miss',
            },
          },
        },
        t,
      ),
    );
    expect(hitHtml).toContain('亲和性规则');
    expect(hitHtml).not.toContain('亲和未命中原因');
  });
});
