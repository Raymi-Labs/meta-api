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

import React, { useRef } from 'react';
import { DatePicker, withField } from '@douyinfe/semi-ui';
import { DATE_RANGE_PRESETS } from '../../../constants/console.constants';
import { useIsMobile } from '../../../hooks/common/useIsMobile';

// Semi 在 needConfirm 下仍会为预设触发 onChange。只让确认和清空写入表单，
// 否则点取消后，下次查询也会发出尚未确认的日期。
const RangeField = withField(function RangePicker({ onChange, ...props }) {
  const picker = useRef(null);
  const isMobile = useIsMobile();
  const handlers = isMobile
    ? {
        onConfirm: onChange,
        onClear: () => onChange([]),
        onClickOutSide: () => picker.current?.close(),
      }
    : { onChange };
  return (
    <DatePicker
      {...props}
      {...handlers}
      ref={picker}
      inputReadOnly={isMobile}
      needConfirm={isMobile}
    />
  );
});

export default function LogDateRange({ t, size }) {
  return (
    <RangeField
      field='dateRange'
      className='log-date-range w-full'
      type='dateTimeRange'
      placeholder={[t('开始时间'), t('结束时间')]}
      showClear
      pure
      size={size}
      presets={DATE_RANGE_PRESETS.map((preset) => ({
        text: t(preset.text),
        start: preset.start(),
        end: preset.end(),
      }))}
    />
  );
}
