import test from 'node:test';
import assert from 'node:assert/strict';
import {
  DEFAULT_INVOICE_CONTENT_OPTIONS,
  MAX_INVOICE_CONTENT_OPTIONS,
  MAX_INVOICE_CONTENT_RUNES,
  MAX_TICKET_DESIRED_CATEGORY_RUNES,
  MAX_TICKET_SCENARIO_RUNES,
  MAX_TICKET_SUBJECT_RUNES,
  buildInvoiceCategoryTicketPayload,
  normalizeInvoiceContentOptions,
  parseInvoiceContentOptionsForSave,
  sanitizeMultiLineBody,
  sanitizeSingleLine,
  sliceRunes,
  trimGoSpace,
} from '../src/components/topup/modals/history/invoiceContentHelper.js';
import {
  applyFreshSiteStatus,
  captureSiteStatusSnapshot,
  invalidateSiteStatusReads,
  readCurrentSiteStatus,
} from '../src/helpers/siteStatusRequest.js';

test('trimGoSpace matches Go unicode.IsSpace semantics for U+0085 and U+FEFF', () => {
  assert.equal(
    trimGoSpace(
      '\t\n\v\f\r \u0085\u00A0\u1680\u2000\u200A\u2028\u2029\u202F\u205F\u3000*服务*技术服务费\u3000\u0085 ',
    ),
    '*服务*技术服务费',
  );
  assert.equal(
    trimGoSpace('\uFEFF*生产生活服务*技术服务费\uFEFF'),
    '\uFEFF*生产生活服务*技术服务费\uFEFF',
  );
  assert.equal(
    trimGoSpace('\u0085 \uFEFF*服务*含BOM类目\uFEFF \t\u0085'),
    '\uFEFF*服务*含BOM类目\uFEFF',
  );
  assert.equal(trimGoSpace('\uFEFF'), '\uFEFF');
  assert.equal(trimGoSpace('\u0085\t\r\n\u3000'), '');
});

test('normalizeInvoiceContentOptions preserves server array exact values (including U+FEFF) and trims raw strings with Go semantics', () => {
  assert.deepEqual(
    normalizeInvoiceContentOptions([
      '\uFEFF*生产生活服务*技术服务费\uFEFF',
      '',
      '*研发和技术服务*算力服务费',
      '\uFEFF*生产生活服务*技术服务费\uFEFF',
      '  *服务*服务端原样保留  ',
    ]),
    [
      '\uFEFF*生产生活服务*技术服务费\uFEFF',
      '*研发和技术服务*算力服务费',
      '  *服务*服务端原样保留  ',
    ],
  );

  assert.deepEqual(
    normalizeInvoiceContentOptions(
      '\u0085  \uFEFF*类目A*\uFEFF  \r\n\r\n*类目B*\r\uFEFF*类目A*\uFEFF\n\u3000*类目C*\u0085',
    ),
    ['\uFEFF*类目A*\uFEFF', '*类目B*', '*类目C*'],
  );

  const fallback = normalizeInvoiceContentOptions('  \u0085 \r\n  ');
  assert.deepEqual(fallback, [...DEFAULT_INVOICE_CONTENT_OPTIONS]);
  fallback.push('mutated');
  assert.equal(DEFAULT_INVOICE_CONTENT_OPTIONS.length, 3);
  assert.deepEqual(normalizeInvoiceContentOptions([]), [
    ...DEFAULT_INVOICE_CONTENT_OPTIONS,
  ]);
  assert.deepEqual(normalizeInvoiceContentOptions(['']), [
    ...DEFAULT_INVOICE_CONTENT_OPTIONS,
  ]);
  assert.deepEqual(normalizeInvoiceContentOptions(null), [
    ...DEFAULT_INVOICE_CONTENT_OPTIONS,
  ]);
});

test('parseInvoiceContentOptionsForSave matches Go ParseAndValidateInvoiceContentOptions 1:1', () => {
  assert.equal(
    parseInvoiceContentOptionsForSave(' \u0085 \n\r\n\t ').error,
    '开票类目至少需要保留 1 项',
  );

  assert.equal(
    parseInvoiceContentOptionsForSave('*类目A*\n*含控制\u0007字符*').error,
    '开票类目不能包含控制字符',
  );
  assert.equal(
    parseInvoiceContentOptionsForSave('*含Tab\t分隔*').error,
    '开票类目不能包含控制字符',
  );
  assert.equal(
    parseInvoiceContentOptionsForSave('*含C1控制\u0085字符*').error,
    '开票类目不能包含控制字符',
  );

  // Leading/trailing U+0085 and tabs are trimmed before control-char check; U+FEFF is preserved
  const withEdgeSpaceAndBom = parseInvoiceContentOptionsForSave(
    '\u0085\t\uFEFF*生产生活服务*技术服务费\uFEFF\t\u0085\n\u0085*研发服务*算力服务费\u0085',
  );
  assert.equal(withEdgeSpaceAndBom.error, '');
  assert.deepEqual(withEdgeSpaceAndBom.options, [
    '\uFEFF*生产生活服务*技术服务费\uFEFF',
    '*研发服务*算力服务费',
  ]);

  // 128 emojis = 128 Unicode code points (256 UTF-16 code units) -> valid
  const exact128Emoji = '🧾'.repeat(MAX_INVOICE_CONTENT_RUNES);
  const ok128 = parseInvoiceContentOptionsForSave(exact128Emoji);
  assert.equal(ok128.error, '');
  assert.deepEqual(ok128.options, [exact128Emoji]);

  // 127 emojis + leading & trailing U+FEFF = 129 runes -> invalid
  const bomOver128 = `\uFEFF${'🧾'.repeat(127)}\uFEFF`;
  assert.equal(
    parseInvoiceContentOptionsForSave(bomOver128).error,
    '单个开票类目不能超过 128 个字符',
  );

  // 129 emojis -> invalid
  const over128Emoji = '🧾'.repeat(MAX_INVOICE_CONTENT_RUNES + 1);
  assert.equal(
    parseInvoiceContentOptionsForSave(over128Emoji).error,
    '单个开票类目不能超过 128 个字符',
  );

  // 50 unique items -> valid; 51 unique items -> invalid
  const fifty = Array.from(
    { length: MAX_INVOICE_CONTENT_OPTIONS },
    (_, i) => `*服务*类目${i + 1}`,
  ).join('\n');
  assert.equal(parseInvoiceContentOptionsForSave(fifty).error, '');

  const fiftyOne = Array.from(
    { length: MAX_INVOICE_CONTENT_OPTIONS + 1 },
    (_, i) => `*服务*类目${i + 1}`,
  ).join('\n');
  assert.equal(
    parseInvoiceContentOptionsForSave(fiftyOne).error,
    '开票类目最多配置 50 项',
  );

  const normalized = parseInvoiceContentOptionsForSave(
    '  *类目1* \r\n\r\n *类目2* \r *类目1* \n',
  );
  assert.equal(normalized.error, '');
  assert.deepEqual(normalized.options, ['*类目1*', '*类目2*']);
  assert.equal(normalized.canonicalText, '*类目1*\n*类目2*');
});

test('sanitize helpers and sliceRunes preserve Unicode code points and U+FEFF without splitting surrogate pairs', () => {
  assert.equal(sliceRunes('🚀🧾✨测试', 3), '🚀🧾✨');
  assert.equal(
    sanitizeSingleLine(
      ' \u0085 \uFEFF*研发*\r\n\t算力\u0000\u001F\u007F\u0085服务\uFEFF  ',
    ),
    '\uFEFF*研发* 算力服务\uFEFF',
  );
  assert.equal(
    sanitizeMultiLineBody('第一行\r\n\t第二行\r第三行\u0000\u0007\u0085'),
    '第一行\n\t第二行\n第三行',
  );
});

test('buildInvoiceCategoryTicketPayload preserves full 128-rune desired category in body and truncates subject to 100 runes', () => {
  assert.equal(MAX_TICKET_DESIRED_CATEGORY_RUNES, 128);
  assert.equal(MAX_TICKET_SUBJECT_RUNES, 100);

  // 80-rune vs 81-rune categories stay distinct in body
  const cat80 = `*服务*${'甲'.repeat(76)}`;
  const cat81 = `${cat80}乙`;
  assert.equal(Array.from(cat80).length, 80);
  assert.equal(Array.from(cat81).length, 81);
  const payload81 = buildInvoiceCategoryTicketPayload({
    desiredCategory: cat81,
    scenarioDescription: '81字长类目防误判测试',
  });
  assert.ok(payload81.body.includes(`【期望开票类目】\n${cat81}\n`));

  // Exact 128-rune emoji category (256 UTF-16 code units) preserved verbatim in body, subject capped at 100 runes
  const exact128Desired = `*研发*${'🚀'.repeat(120)}算力服务`;
  assert.equal(Array.from(exact128Desired).length, 128);
  const longScenario = `第一行\r\n\t带制表符\u0000\u0007\u0085\n${'🧾'.repeat(4900)}`;

  const payload = buildInvoiceCategoryTicketPayload({
    desiredCategory: `${exact128Desired}\u0007extra`,
    scenarioDescription: longScenario,
    invoiceForm: {
      invoiceType: 'special',
      titleType: 'company',
      title: '上海曜算测试\r\n科技有限公司\u0007',
      invoiceContent: '*生产生活服务*技术服务费',
      sourceType: 'system_order',
    },
    selectedOrderCount: 2,
    totalMoneyText: '¥128.00',
    invoiceTypeLabel: '专票',
    titleTypeLabel: '企业',
    sourceTypeLabel: '平台订单',
  });

  assert.equal(payload.category, 'invoice');
  assert.equal(Array.from(payload.subject).length, MAX_TICKET_SUBJECT_RUNES);
  assert.ok(!/[\u0000-\u001F\u007F-\u009F]/.test(payload.subject));
  assert.ok(payload.subject.startsWith('【新增开票类目申请】'));
  assert.equal(
    payload.subject,
    `【新增开票类目申请】${sliceRunes(exact128Desired, 90)}`,
  );

  // Full 128-rune category preserved in body without 80-rune or 90-rune truncation
  assert.ok(payload.body.includes(`【期望开票类目】\n${exact128Desired}\n`));
  assert.ok(!payload.body.includes(`${exact128Desired}extra`));

  assert.ok(Array.from(payload.body).length <= 5000);
  assert.ok(
    !/[\u0000-\u0008\u000B\u000C\u000E-\u001F\u007F-\u009F\r]/.test(
      payload.body,
    ),
  );
  assert.ok(payload.body.includes('【期望开票类目】'));
  assert.ok(payload.body.includes('【报销/使用场景说明】'));
  assert.ok(payload.body.includes('【当前发票草稿上下文】'));
  assert.ok(payload.body.includes('- 发票类型：专票'));
  assert.ok(payload.body.includes('- 抬头类型：企业'));
  assert.ok(payload.body.includes('- 发票抬头：上海曜算测试 科技有限公司'));
  assert.ok(payload.body.includes('- 当前已选类目：*生产生活服务*技术服务费'));
  assert.ok(payload.body.includes('- 凭证来源：平台订单'));
  assert.ok(payload.body.includes('- 已选笔数与金额：2 笔 / ¥128.00'));
  assert.equal(MAX_TICKET_SCENARIO_RUNES, 4000);
});

test('applyFreshSiteStatus prevents stale /api/status overwrites across same-tab invalidations and cross-tab localStorage updates', async () => {
  const prevDescriptor = Object.getOwnPropertyDescriptor(
    globalThis,
    'localStorage',
  );
  const store = new Map();
  const mockStorage = {
    getItem: (key) => (store.has(key) ? store.get(key) : null),
    setItem: (key, val) => store.set(key, String(val)),
    removeItem: (key) => store.delete(key),
  };
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: mockStorage,
  });

  try {
    // 1. Fresh response persists and dispatches
    store.set(
      'status',
      JSON.stringify({
        _qn: 'new-api',
        system_name: 'Meta API',
        invoice_content_options: ['*旧类目*'],
      }),
    );
    const snap1 = await captureSiteStatusSnapshot();
    const persisted = [];
    const dispatched = [];
    const freshData = {
      _qn: 'new-api',
      system_name: 'Meta API',
      invoice_content_options: ['*新鲜类目A*', '*新鲜类目B*'],
    };
    const res1 = await applyFreshSiteStatus(
      freshData,
      snap1,
      (action) => dispatched.push(action),
      {
        persistStatusData: (d) => {
          persisted.push(d);
          store.set('status', JSON.stringify(d));
        },
        requireCanonical: true,
      },
    );
    assert.equal(res1.applied, true);
    assert.equal(res1.stale, false);
    assert.equal(persisted.length, 1);
    assert.deepEqual(
      dispatched.at(-1).payload.invoice_content_options,
      freshData.invoice_content_options,
    );

    // 2. Cross-tab storage update during in-flight request rejects stale response and syncs newer cache
    const snap2 = await captureSiteStatusSnapshot();
    const crossTabStatus = {
      _qn: 'new-api',
      system_name: 'Meta API',
      invoice_content_options: ['*跨标签最新类目*'],
    };
    store.set('status', JSON.stringify(crossTabStatus));

    const res2 = await applyFreshSiteStatus(
      {
        _qn: 'new-api',
        system_name: 'Meta API',
        invoice_content_options: ['*迟到旧响应类目*'],
      },
      snap2,
      (action) => dispatched.push(action),
      {
        persistStatusData: (d) => {
          persisted.push(d);
          store.set('status', JSON.stringify(d));
        },
      },
    );
    assert.equal(res2.applied, false);
    assert.equal(res2.stale, true);
    assert.equal(persisted.length, 1);
    assert.deepEqual(JSON.parse(store.get('status')).invoice_content_options, [
      '*跨标签最新类目*',
    ]);
    assert.deepEqual(dispatched.at(-1).payload.invoice_content_options, [
      '*跨标签最新类目*',
    ]);

    // 3. Same-tab revision invalidation rejects stale response without clobbering storage
    const snap3 = await captureSiteStatusSnapshot();
    let resolveInFlight;
    const readPromise = readCurrentSiteStatus(
      () =>
        new Promise((resolve) => {
          resolveInFlight = resolve;
        }),
    );
    invalidateSiteStatusReads();
    resolveInFlight({
      data: {
        success: true,
        data: {
          _qn: 'new-api',
          system_name: 'Meta API',
          invoice_content_options: ['*同页失效旧类目*'],
        },
      },
    });
    const readOut = await readPromise;
    assert.equal(readOut, null);
    const res3 = await applyFreshSiteStatus(
      readOut,
      snap3,
      (action) => dispatched.push(action),
      {
        persistStatusData: (d) => {
          persisted.push(d);
          store.set('status', JSON.stringify(d));
        },
      },
    );
    assert.equal(res3.applied, false);
    assert.equal(res3.stale, true);
    assert.equal(persisted.length, 1);
    assert.deepEqual(JSON.parse(store.get('status')).invoice_content_options, [
      '*跨标签最新类目*',
    ]);
  } finally {
    if (prevDescriptor) {
      Object.defineProperty(globalThis, 'localStorage', prevDescriptor);
    } else {
      delete globalThis.localStorage;
    }
  }
});

function mockStatusStorage(t, data) {
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  const store = new Map([['status', JSON.stringify(data)]]);
  const storage = {
    getItem: (key) => store.get(key) ?? null,
    setItem: (key, value) => store.set(key, String(value)),
  };
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: storage,
  });
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, 'localStorage', previous);
    else delete globalThis.localStorage;
  });
  return {
    read: () => JSON.parse(storage.getItem('status')),
    write: (value) => storage.setItem('status', JSON.stringify(value)),
  };
}

test('a newer identical status response fences off late reads, even in another tab', async (t) => {
  const data = { system_name: 'Meta API', invoice_content_options: ['有效'] };
  const cache = mockStatusStorage(t, data);
  const other = await import('../src/helpers/siteStatusRequest.js?second-tab');
  const older = await captureSiteStatusSnapshot();
  const newer = await other.captureSiteStatusSnapshot();
  await other.applyFreshSiteStatus(data, newer, null, {
    persistStatusData: cache.write,
  });
  const late = await applyFreshSiteStatus(
    { ...data, invoice_content_options: ['已停用'] },
    older,
    null,
    { persistStatusData: cache.write },
  );
  assert.equal(late.stale, true);
  assert.deepEqual(cache.read(), data);
});

test('a build change alone does not discard an in-flight category refresh', async (t) => {
  const data = {
    system_name: 'Meta API',
    build_commit: 'a',
    invoice_content_options: ['旧'],
  };
  const cache = mockStatusStorage(t, data);
  const snap = await captureSiteStatusSnapshot();
  cache.write({ ...data, build_commit: 'b' });
  const fresh = await applyFreshSiteStatus(
    { ...data, invoice_content_options: ['新'] },
    snap,
    null,
    { persistStatusData: cache.write },
  );
  assert.equal(fresh.applied, true);
  assert.deepEqual(cache.read(), {
    ...data,
    build_commit: 'b',
    invoice_content_options: ['新'],
  });
});

test('enterprise and invoice settings merge with the latest cache and fence off an old personal status read', async (t) => {
  const initial = {
    system_name: 'Meta API',
    enterprise_enabled: false,
    invoice_content_options: ['旧'],
  };
  const cache = mockStatusStorage(t, initial);
  const personal = await captureSiteStatusSnapshot();
  const settings = await import('../src/helpers/siteStatusRequest.js?settings');
  await settings.publishSiteStatusPatch(
    { invoice_content_options: ['新'] },
    initial,
  );
  await settings.publishSiteStatusPatch({ enterprise_enabled: true }, initial);
  const late = await applyFreshSiteStatus(initial, personal, null, {
    persistStatusData: cache.write,
  });
  assert.equal(late.stale, true);
  assert.deepEqual(late.status, cache.read());
  assert.deepEqual(cache.read(), {
    ...initial,
    enterprise_enabled: true,
    invoice_content_options: ['新'],
  });
});

test('a cancelled response cannot publish or invalidate an earlier successful read', async (t) => {
  const cache = mockStatusStorage(t, { invoice_content_options: ['旧'] });
  const valid = await captureSiteStatusSnapshot();
  const cancelled = await captureSiteStatusSnapshot();
  const controller = new AbortController();
  controller.abort();
  const rejected = await applyFreshSiteStatus(
    { invoice_content_options: ['取消'] },
    cancelled,
    null,
    { signal: controller.signal },
  );
  assert.equal(rejected.applied, false);
  assert.deepEqual(cache.read().invoice_content_options, ['旧']);
  const accepted = await applyFreshSiteStatus(
    { invoice_content_options: ['新'] },
    valid,
  );
  assert.equal(accepted.applied, true);
  assert.deepEqual(cache.read().invoice_content_options, ['新']);
});
