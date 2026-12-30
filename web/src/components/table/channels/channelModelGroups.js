import { sortTokenGroupOptions } from '../tokens/tokenGroupUtils.js';
import { buildVendorSections } from '../tokens/tokenGroupSelection.js';
import { createGroupVendorResolver } from '../../../helpers/channelCategory.js';

// Normalize only lookup text. Whitespace inside tiers and the submitted
// group names can be significant, even when two options look similar.
const searchText = (value) =>
  String(value ?? '')
    .trim()
    .toLowerCase()
    .replace(/\s*[·・•]\s*/gu, '·');

export function filterChannelGroup(input, option) {
  const keyword = searchText(input);
  return (
    !keyword ||
    searchText(option?.value).includes(keyword) ||
    searchText(option?.label).includes(keyword)
  );
}

export function channelGroupCatalog(data, otherLabel) {
  const names = Array.isArray(data) ? data : data?.groups;
  if (!Array.isArray(names)) throw new Error('Invalid channel group catalog');
  const allowed = new Set(names.filter((name) => name && name !== 'auto'));
  const options = sortTokenGroupOptions(
    [...allowed].map((value) => ({ value, label: value })),
  );
  // Older servers and private groups offer no proof of emptiness.
  const empty = new Set(
    Array.isArray(data.empty_groups) ? data.empty_groups : [],
  );
  const catalog = Object.create(null);
  const vendors = Object.create(null);
  for (const { name, vendor, groups } of data.models || []) {
    if (!name || !Array.isArray(groups)) continue;
    const valid = [...new Set(groups.filter((group) => allowed.has(group)))];
    if (!valid.length) continue;
    for (const group of valid) empty.delete(group);
    catalog[name] = valid;
    vendors[name] = vendor || otherLabel;
  }
  const sections = buildVendorSections(catalog, vendors, '', otherLabel);
  const byVendor = new Map();
  const rows = [];
  for (const { vendor, groups, models } of sections) {
    const matches = options.filter(({ value }) => groups.has(value));
    byVendor.set(vendor, matches);
    const byGroup = new Map(matches.map(({ value }) => [value, []]));
    for (const name of models) {
      for (const group of catalog[name]) byGroup.get(group).push(name);
    }
    for (const [group, names] of byGroup) {
      rows.push({ vendor, group, models: names });
    }
  }
  const vendorOptions = sections.map(({ vendor, groups }) => ({
    value: vendor,
    label: vendor + ' · ' + groups.size,
  }));
  // Keep the model lookup and its counts strictly model-backed.
  const pickerByVendor = new Map(byVendor);
  if (empty.size) {
    const resolve = createGroupVendorResolver(
      [...byVendor.keys()].filter((vendor) => vendor !== otherLabel),
    );
    const additions = new Map();
    for (const group of empty) {
      if (!allowed.has(group)) continue;
      const prefix = group.split(/[·・•]/u, 1)[0].trim();
      if (!prefix) continue;
      const vendor = resolve(prefix, true);
      if (!vendor) continue;
      if (!additions.has(vendor)) additions.set(vendor, new Set());
      additions.get(vendor).add(group);
    }
    for (const [vendor, groups] of additions) {
      for (const { value } of byVendor.get(vendor) || []) groups.add(value);
      pickerByVendor.set(
        vendor,
        options.filter(({ value }) => groups.has(value)),
      );
    }
  }
  const pickerVendorOptions = [...pickerByVendor.keys()]
    .sort((a, b) =>
      a === otherLabel ? 1 : b === otherLabel ? -1 : a.localeCompare(b),
    )
    .map((vendor) => ({
      value: vendor,
      label: vendor + ' · ' + pickerByVendor.get(vendor).length,
    }));
  return {
    options,
    vendorOptions,
    byVendor,
    pickerVendorOptions,
    pickerByVendor,
    rows,
  };
}

export function searchChannelModelGroups(rows, vendor, search) {
  const keyword = search.trim().toLowerCase();
  const groupKeyword = searchText(keyword);
  const matches = (name) => name.toLowerCase().includes(keyword);
  const result = [];
  for (const row of rows) {
    if (vendor && row.vendor !== vendor) continue;
    if (
      !keyword ||
      matches(row.vendor) ||
      searchText(row.group).includes(groupKeyword)
    ) {
      result.push(row);
    } else {
      const models = row.models.filter(matches);
      if (models.length) result.push({ ...row, models });
    }
  }
  return result;
}
