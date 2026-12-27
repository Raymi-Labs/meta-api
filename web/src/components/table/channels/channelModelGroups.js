import { sortTokenGroupOptions } from '../tokens/tokenGroupUtils.js';
import { buildVendorSections } from '../tokens/tokenGroupSelection.js';

// Names are configuration choices, not evidence of a vendor. A group may
// support several vendors, or have no enabled models yet.
export function channelGroupCatalog(data, otherLabel) {
  const names = Array.isArray(data) ? data : data?.groups;
  if (!Array.isArray(names)) throw new Error('Invalid channel group catalog');
  const allowed = new Set(names.filter((name) => name && name !== 'auto'));
  const options = sortTokenGroupOptions(
    [...allowed].map((value) => ({ value, label: value })),
  );
  const catalog = Object.create(null);
  const vendors = Object.create(null);
  for (const { name, vendor, groups } of data.models || []) {
    if (!name || !Array.isArray(groups)) continue;
    const valid = [...new Set(groups.filter((group) => allowed.has(group)))];
    if (!valid.length) continue;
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
  return { options, vendorOptions, byVendor, rows };
}

export function searchChannelModelGroups(rows, vendor, search) {
  const keyword = search.trim().toLowerCase();
  const matches = (name) => name.toLowerCase().includes(keyword);
  const result = [];
  for (const row of rows) {
    if (vendor && row.vendor !== vendor) continue;
    if (!keyword || matches(row.vendor) || matches(row.group)) {
      result.push(row);
    } else {
      const models = row.models.filter(matches);
      if (models.length) result.push({ ...row, models });
    }
  }
  return result;
}
