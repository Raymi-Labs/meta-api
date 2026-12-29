import assert from 'node:assert/strict';
import {
  getTagAggregationStatus,
  summarizeTagChannels,
} from '../src/components/table/channels/tagAggregationStatus.js';

const allEnabled = getTagAggregationStatus([
  { status: 1, effective_available: true },
  { status: 1, effective_available: true },
]);

assert.equal(allEnabled.totalCount, 2);
assert.equal(allEnabled.disabledCount, 0);
assert.equal(allEnabled.enabledCount, 2);
assert.equal(allEnabled.isAllEnabled, true);
assert.equal(allEnabled.isAllDisabled, false);
assert.equal(allEnabled.isMixed, false);

const mixedWithPendingRetry = getTagAggregationStatus([
  { status: 1, effective_available: true },
  { status: 1, effective_available: false },
  { status: 2, effective_available: false },
  { status: 3, effective_available: false },
  { status: 1, effective_available: true },
]);

assert.equal(mixedWithPendingRetry.totalCount, 5);
assert.equal(mixedWithPendingRetry.enabledCount, 2);
assert.equal(mixedWithPendingRetry.disabledCount, 3);
assert.equal(mixedWithPendingRetry.progressPercent, 40);
assert.equal(mixedWithPendingRetry.progressStroke, 'var(--semi-color-warning)');
assert.equal(mixedWithPendingRetry.isMixed, true);

const allDisabled = getTagAggregationStatus([
  { status: 2, effective_available: false },
  { status: 3, effective_available: false },
  { status: 1, effective_available: false },
]);

assert.equal(allDisabled.totalCount, 3);
assert.equal(allDisabled.enabledCount, 0);
assert.equal(allDisabled.disabledCount, 3);
assert.equal(allDisabled.isAllEnabled, false);
assert.equal(allDisabled.isAllDisabled, true);
assert.equal(allDisabled.isMixed, false);

const mostlyEnabled = getTagAggregationStatus([
  { status: 1, effective_available: true },
  { status: 1, effective_available: true },
  { status: 1, effective_available: true },
  { status: 1, effective_available: false },
]);

assert.equal(mostlyEnabled.progressPercent, 75);
assert.equal(mostlyEnabled.progressStroke, 'var(--semi-color-success)');

console.log('tag aggregation status checks passed');

const siblings = [
  { group: 'svip,open', response_time: 900 },
  { group: 'vip,open', response_time: 100 },
  { group: 'svip,openai', response_time: 0 },
  { group: 'vip', response_time: 500 },
];
assert.deepEqual(summarizeTagChannels(siblings), {
  group: 'svip,open,vip,openai',
  response_time: 500,
});
assert.equal(summarizeTagChannels([...siblings].reverse()).response_time, 500);
assert.equal(summarizeTagChannels([siblings[0]]).response_time, 900);
assert.equal(summarizeTagChannels([siblings[2]]).response_time, 0);
