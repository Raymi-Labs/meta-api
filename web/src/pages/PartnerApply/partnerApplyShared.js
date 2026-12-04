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

// 供货商申请前后端共享契约：枚举顺序与取值必须与后端 service 保持一致。

export const PARTNER_MAX_GROUPS = 20;
export const PARTNER_MAX_MODELS = 30;
export const PARTNER_MAX_RATIO = 1000;

export const PARTNER_LIMITS = {
  siteName: 100,
  siteURL: 500,
  contact: 200,
  note: 1000,
  groupName: 80,
  modelName: 100,
  description: 500,
  adminNote: 500,
  keyword: 100,
};

// label 为中文源串时通过 t() 翻译；translate=false 的品牌名原样显示。
export const PARTNER_CONTACT_TYPES = [
  { value: 'wechat', label: '微信', translate: true },
  { value: 'telegram', label: 'Telegram' },
  { value: 'qq', label: 'QQ' },
  { value: 'email', label: '邮箱', translate: true },
  { value: 'phone', label: '手机号', translate: true },
  { value: 'x', label: 'X (Twitter)' },
  { value: 'other', label: '其他', translate: true },
];

export const PARTNER_PLATFORMS = [
  { value: 'openai', label: 'OpenAI' },
  { value: 'anthropic', label: 'Anthropic (Claude)' },
  { value: 'gemini', label: 'Google Gemini' },
  { value: 'vertex', label: 'Vertex AI' },
  { value: 'azure', label: 'Azure OpenAI' },
  { value: 'aws', label: 'AWS Bedrock' },
  { value: 'deepseek', label: 'DeepSeek' },
  { value: 'xai', label: 'xAI (Grok)' },
  { value: 'openrouter', label: 'OpenRouter' },
  { value: 'aliyun', label: '阿里云百炼', translate: true },
  { value: 'volcengine', label: '火山引擎', translate: true },
  { value: 'zhipu', label: '智谱 AI', translate: true },
  { value: 'moonshot', label: 'Moonshot (Kimi)' },
  { value: 'minimax', label: 'MiniMax' },
  { value: 'siliconflow', label: '硅基流动', translate: true },
  { value: 'mistral', label: 'Mistral' },
  { value: 'cohere', label: 'Cohere' },
  { value: 'midjourney', label: 'Midjourney' },
  { value: 'suno', label: 'Suno' },
  { value: 'kling', label: '可灵', translate: true },
  { value: 'other', label: '其他', translate: true },
];

export const PARTNER_STATUSES = [
  { value: 'pending', label: '待处理', color: 'amber' },
  { value: 'contacted', label: '已联系', color: 'cyan' },
  { value: 'approved', label: '已通过', color: 'green' },
  { value: 'rejected', label: '已拒绝', color: 'grey' },
];

const translateOption = (option, t) =>
  option.translate ? t(option.label) : option.label;

export const partnerOptions = (options, t) =>
  options.map((option) => ({
    value: option.value,
    label: translateOption(option, t),
  }));

export const partnerOptionLabel = (options, value, t) => {
  const option = options.find((item) => item.value === value);
  return option ? translateOption(option, t) : value || '-';
};

export const partnerStatus = (value) =>
  PARTNER_STATUSES.find((item) => item.value === value) || {
    value,
    label: value || '-',
    color: 'grey',
  };

// 与后端 partnerApplicationSecretPatterns 对齐：拦截常见密钥，放行 sk-zhangsan 等短微信号。
const SECRET_PATTERNS = [
  /\bsk-(?:ant-|proj-|or-v1-|live-|test-)?[a-z0-9._-]{20,}/i,
  /\bAIza[0-9A-Za-z_-]{20,}/,
  /\b(?:gh[pousr]_[A-Za-z0-9_]{20,}|github_pat_[A-Za-z0-9_]{20,})/,
  /\b(?:AKIA|ASIA)[0-9A-Z]{16}\b/,
  /\b(?:xox[baprs]-[A-Za-z0-9-]{20,}|xai-[A-Za-z0-9_-]{20,})/,
  /\bBearer\s+[A-Za-z0-9._~+/=-]{16,}/i,
  /\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}/,
  /-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----/,
];

export const containsPartnerSecret = (text) =>
  SECRET_PATTERNS.some((pattern) => pattern.test(String(text || '')));

const runeLength = (value) => [...String(value || '')].length;
// eslint-disable-next-line no-control-regex
const CONTROL_SINGLE_LINE = /[\u0000-\u001f\u007f-\u009f]/;
// eslint-disable-next-line no-control-regex
const CONTROL_MULTILINE =
  /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/;

export const validPartnerText = (value, min, max, multiline = false) => {
  const length = runeLength(value);
  if (length < min || length > max) return false;
  return !(multiline ? CONTROL_MULTILINE : CONTROL_SINGLE_LINE).test(value);
};

const parseHTTPURL = (value) => {
  try {
    const parsed = new URL(String(value || '').trim());
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:')
      return null;
    if (!parsed.hostname || parsed.username || parsed.password) return null;
    return parsed;
  } catch {
    return null;
  }
};

export const isValidPartnerSiteURL = (value) => !!parseHTTPURL(value);

// 仅允许渲染合法 http/https 外链，其他内容按纯文本显示。
export const safePartnerHref = (value) => {
  const parsed = parseHTTPURL(value);
  return parsed ? parsed.href : null;
};

export const newPartnerGroup = () => ({
  key: `${Date.now()}-${Math.random().toString(16).slice(2)}`,
  name: '',
  platform: '',
  ratio: 1,
  models: [],
  description: '',
});

export const emptyPartnerForm = () => ({
  site_name: '',
  site_url: '',
  contact_type: 'wechat',
  contact: '',
  note: '',
  groups: [newPartnerGroup()],
});

export const normalizePartnerModels = (models) => {
  const seen = new Set();
  const result = [];
  for (const item of models || []) {
    const name = String(item || '').trim();
    if (!name || seen.has(name)) continue;
    seen.add(name);
    result.push(name);
  }
  return result;
};

// 返回 { errors, payload }；errors 的键为字段路径（如 groups.0.ratio），值为中文源串与插值参数。
export const validatePartnerForm = (form) => {
  const errors = {};
  const set = (key, message, params) => {
    if (!errors[key]) errors[key] = { message, params };
  };
  const siteName = form.site_name.trim();
  const siteURL = form.site_url.trim();
  const contact = form.contact.trim();
  const note = form.note.trim();
  if (!siteName) set('site_name', '请填写站点名称');
  else if (!validPartnerText(siteName, 1, PARTNER_LIMITS.siteName))
    set('site_name', '站点名称最多 {{max}} 个字符，且不能包含控制字符', {
      max: PARTNER_LIMITS.siteName,
    });
  if (
    siteURL &&
    (!validPartnerText(siteURL, 0, PARTNER_LIMITS.siteURL) ||
      !isValidPartnerSiteURL(siteURL))
  )
    set(
      'site_url',
      '站点地址仅支持有效的 http 或 https 地址，且不能包含账号密码',
    );
  if (!PARTNER_CONTACT_TYPES.some((item) => item.value === form.contact_type))
    set('contact_type', '请选择联系方式类型');
  if (!contact) set('contact', '请填写联系方式');
  else if (!validPartnerText(contact, 1, PARTNER_LIMITS.contact))
    set('contact', '联系方式最多 {{max}} 个字符，且不能包含控制字符', {
      max: PARTNER_LIMITS.contact,
    });
  if (!validPartnerText(note, 0, PARTNER_LIMITS.note, true))
    set('note', '备注最多 {{max}} 个字符', { max: PARTNER_LIMITS.note });

  const groups = form.groups || [];
  if (groups.length < 1 || groups.length > PARTNER_MAX_GROUPS)
    set('groups', '可提供的分组数量应为 1 到 {{max}} 个', {
      max: PARTNER_MAX_GROUPS,
    });
  const payloadGroups = groups.map((group, index) => {
    const prefix = `groups.${index}`;
    const name = group.name.trim();
    const description = group.description.trim();
    const models = normalizePartnerModels(group.models);
    const ratio = Number(group.ratio);
    if (!name) set(`${prefix}.name`, '请填写分组名称');
    else if (!validPartnerText(name, 1, PARTNER_LIMITS.groupName))
      set(`${prefix}.name`, '分组名称最多 {{max}} 个字符', {
        max: PARTNER_LIMITS.groupName,
      });
    if (!PARTNER_PLATFORMS.some((item) => item.value === group.platform))
      set(`${prefix}.platform`, '请选择平台');
    if (
      group.ratio === null ||
      group.ratio === '' ||
      !Number.isFinite(ratio) ||
      ratio <= 0 ||
      ratio > PARTNER_MAX_RATIO
    )
      set(`${prefix}.ratio`, '倍率必须大于 0 且不超过 {{max}}', {
        max: PARTNER_MAX_RATIO,
      });
    if (models.length > PARTNER_MAX_MODELS)
      set(`${prefix}.models`, '最多填写 {{max}} 个主要模型', {
        max: PARTNER_MAX_MODELS,
      });
    else if (
      models.some(
        (model) => !validPartnerText(model, 1, PARTNER_LIMITS.modelName),
      )
    )
      set(`${prefix}.models`, '模型名称最多 {{max}} 个字符', {
        max: PARTNER_LIMITS.modelName,
      });
    if (!validPartnerText(description, 0, PARTNER_LIMITS.description, true))
      set(`${prefix}.description`, '说明信息最多 {{max}} 个字符', {
        max: PARTNER_LIMITS.description,
      });
    return { name, platform: group.platform, ratio, models, description };
  });

  const payload = {
    site_name: siteName,
    site_url: siteURL,
    contact_type: form.contact_type,
    contact,
    note,
    groups: payloadGroups,
  };
  if (Object.keys(errors).length === 0) {
    const text = [
      siteName,
      siteURL,
      contact,
      note,
      ...payloadGroups.flatMap((group) => [
        group.name,
        group.description,
        ...group.models,
      ]),
    ].join('\n');
    if (containsPartnerSecret(text))
      set('form', '请勿提交 API 密钥、访问令牌或私钥');
  }
  return { errors, payload };
};

export const formatPartnerRatio = (value) => {
  const ratio = Number(value);
  if (!Number.isFinite(ratio)) return '-';
  return `×${Number(ratio.toFixed(4))}`;
};

export const partnerRatioRange = (groups) => {
  const ratios = (groups || [])
    .map((group) => Number(group.ratio))
    .filter(Number.isFinite);
  if (!ratios.length) return '-';
  const min = Math.min(...ratios);
  const max = Math.max(...ratios);
  return min === max
    ? formatPartnerRatio(min)
    : `${formatPartnerRatio(min)} – ${formatPartnerRatio(max)}`;
};

export const formatPartnerTime = (seconds, language) =>
  seconds
    ? new Date(Number(seconds) * 1000).toLocaleString(language || undefined)
    : '-';

export const partnerErrorMessage = (failure, fallback) =>
  failure?.response?.data?.message || failure?.message || fallback;
