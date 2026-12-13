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

import React from 'react';
import LogColumnSelector from '../../../common/ui/LogColumnSelector';
import { getLogsColumns } from '../UsageLogsColumnDefs';

export default function ColumnSelectorModal(props) {
  const { isAdminUser, COLUMN_KEYS } = props;
  const adminOnly = [
    COLUMN_KEYS.CHANNEL,
    COLUMN_KEYS.USERNAME,
    COLUMN_KEYS.RETRY,
  ];
  const columns = getLogsColumns(props).filter(
    ({ key }) => isAdminUser || !adminOnly.includes(key),
  );
  return <LogColumnSelector {...props} columns={columns} />;
}
