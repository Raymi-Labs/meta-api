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
export const cleanupKey = (id, model) => JSON.stringify([id, model]);

export function cleanupRows(channels, query = '') {
  const needle = query.trim().toLowerCase();
  const rows = [];
  for (const { id, name, candidates } of channels) {
    const matchesChannel = `${name} #${id}`.toLowerCase().includes(needle);
    for (const candidate of candidates) {
      if (matchesChannel || candidate.model.toLowerCase().includes(needle))
        rows.push({
          ...candidate,
          id,
          name,
          key: cleanupKey(id, candidate.model),
        });
    }
  }
  return rows;
}

export function selectExactModels(rows, input) {
  const names = new Set(
    input
      .split(/[,，;；\n\r\t]+/)
      .map((value) => value.trim())
      .filter(Boolean),
  );
  const selected = rows.filter((row) => names.has(row.model));
  for (const row of selected) names.delete(row.model);
  return {
    keys: new Set(selected.map((row) => row.key)),
    unmatched: [...names],
  };
}

export function cleanupTargets(channels, selected) {
  return channels
    .map(({ id, version, candidates }) => ({
      id,
      version,
      models: candidates
        .filter((r) => selected.has(cleanupKey(id, r.model)))
        .map((r) => r.model),
    }))
    .filter((r) => r.models.length);
}
