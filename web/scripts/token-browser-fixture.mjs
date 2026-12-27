import { withBrowserFixture } from './console-browser-fixture.mjs';

const entry = `
import React, { useState } from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router-dom';
import { initReactI18next } from 'react-i18next';
import i18n from 'i18next';
import de from '/src/i18n/locales/de.json';
import { API } from '/src/helpers/apiCore';
import { UserContext } from '/src/context/User';
import { StatusContext } from '/src/context/Status';
import EditTokenModal from '/src/components/table/tokens/modals/EditTokenModal';
import TokenTestModal from '/src/components/table/tokens/modals/TokenTestModal';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import '/src/index.css';
localStorage.setItem('user', JSON.stringify({ id: 901, role: 100 }));
i18n
  .use(initReactI18next)
  .init({ lng: 'zh', resources: { zh: { translation: {} }, de } });
const qa = (window.qa = {
  language: (lng) => i18n.changeLanguage(lng),
  writes: [],
  tests: [],
  user: 901,
  health: true,
  token: {
    id: 99,
    name: 'fixture',
    group: 'default',
    routing_config: '',
    expired_time: -1,
    unlimited_quota: true,
    model_limits: '',
    channel_limits: '',
  },
});
const response = (data) => ({ data: { success: true, data } });
const models = [
  { name: 'model-a', groups: ['default', 'vip'], vendor: 'Alpha' },
  { name: 'model-b', groups: ['vip'], vendor: 'Beta' },
  { name: 'long-model-id', groups: ['unknown'], vendor: 'LongVendor'.repeat(8) },
];
const groups = {
  default: { ratio: 1, desc: 'primary' },
  vip: { ratio: 0.38, desc: 'backup' },
  free: {
    ratio: 0,
    desc: '<script>window.unsafe=true</script>' + '长'.repeat(180),
  },
  unknown: { desc: 'unknown' },
  failed: { ratio: 1 },
  auto: { ratio: 'auto' },
};
API.get = async (url, { params = {} } = {}) => {
  if (url === '/api/user/self/groups') {
    const data = { ...groups, ['user-' + qa.user]: { ratio: 1 } };
    if (qa.holdGroups) {
      data['obsolete-response'] = { ratio: 1 };
      qa.holdGroups = false;
      await new Promise((resolve) => (qa.releaseGroups = resolve));
    }
    return response(data);
  }
  if (url === '/api/health/groups')
    return response({
      enabled: qa.health,
      groups: [
        {
          group: 'failed',
          request_count: 3,
          success_count: 0,
          success_rate: 0,
        },
        {
          group: 'free',
          request_count: 0,
          success_count: 0,
          success_rate: null,
        },
      ],
    });
  if (url === '/api/token/models') {
    if (qa.failCatalog && params.routing_config) {
      qa.failCatalog = false;
      return { data: { success: false } };
    }
    const allowed =
      JSON.parse(params.routing_config || '{}').groups ||
      (params.group ? [params.group] : ['default', 'vip']);
    const result = response(
      models.filter((m) => m.groups.some((g) => allowed.includes(g))),
    );
    result.data.groups = JSON.parse(qa.token.routing_config || '{}').groups || [
      qa.token.group,
    ];
    return result;
  }
  if (url === '/api/token/channels')
    return response([{ id: 77, name: 'legacy', available: false }]);
  if (url === '/api/token/99') return response(structuredClone(qa.token));
  if (url === '/api/token/100')
    return response({ ...qa.token, id: 100, name: 'second' });
  return response({});
};
const save = async (url, body) => {
  if (url === '/api/token/test/99') {
    qa.tests.push(body);
    return response({});
  }
  if (url !== '/api/token/') throw Error('unexpected write ' + url);
  qa.writes.push(structuredClone(body));
  if (qa.fail) {
    qa.fail = false;
    return { data: { success: false, message: 'retry' } };
  }
  if (qa.holdSave) {
    qa.holdSave = false;
    await new Promise((resolve) => (qa.releaseSave = resolve));
  }
  qa.token = { ...qa.token, ...body };
  return response({});
};
API.post = API.put = save;
function App() {
  const [visible, show] = useState(true),
    [edit, setEdit] = useState({}),
    [test, setTest] = useState(false),
    [user, setUser] = useState(901);
  qa.open = (id, sellable = false) => {
    setTest(false);
    setEdit(
      id
        ? {
            id,
            status: 1,
            source_type: sellable ? 'sellable_token' : undefined,
          }
        : {},
    );
    show(true);
  };
  qa.close = () => show(false);
  qa.switch = (id) => {
    qa.user = id;
    setUser(id);
  };
  qa.test = () => {
    show(false);
    setTest(true);
  };
  return (
    <BrowserRouter>
      <UserContext.Provider
        value={[{ user: { id: user, role: 100 } }, () => {}]}
      >
        <StatusContext.Provider
          value={[{ status: { quota_per_unit: 500000 } }, () => {}]}
        >
          <EditTokenModal
            visiable={visible}
            editingToken={edit}
            handleClose={() => show(false)}
            refresh={() => {}}
          />
          <TokenTestModal
            visible={test}
            token={{ id: 99, name: 'fixture' }}
            onCancel={() => setTest(false)}
          />
        </StatusContext.Provider>
      </UserContext.Provider>
    </BrowserRouter>
  );
}
createRoot(document.getElementById('root')).render(<App />);
`;
export const withTokenFixture = (check) => withBrowserFixture(entry, check);
export const choice = (name) =>
  'input[name="token-group-choice"][value="' + name + '"]';
export const sections = (page) =>
  page.$$eval('details.token-editor__section', (els) =>
    els.map((el) => el.open),
  );
export async function saveToken(page) {
  const count = await page.evaluate(() => window.qa.writes.length);
  const submit = await page.waitForFunction(() =>
    [...document.querySelectorAll('.token-editor__submit')].find(
      (el) => !el.disabled && el.getClientRects().length,
    ),
  );
  await submit.evaluate((el) => el.click());
  await page.waitForFunction(
    (count) => window.qa.writes.length > count,
    {},
    count,
  );
  return page.evaluate(() => window.qa.writes.at(-1));
}
export async function openToken(page, id, sellable = false) {
  await page.evaluate(
    (id, sellable) => window.qa.open(id, sellable),
    id,
    sellable,
  );
  await page.waitForSelector(choice('default'), { visible: true });
  if (id)
    await page.waitForFunction(
      () => document.querySelector('#name')?.value === window.qa.token.name,
    );
}
