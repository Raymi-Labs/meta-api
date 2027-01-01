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

import React, { useEffect, useRef } from 'react';
import WorldMapArt from '../../components/common/WorldMapArt';
import { attachWorldMapMotion } from './worldMapMotion';

export default function WorldMap() {
  const rootRef = useRef(null);
  useEffect(() => {
    const root = rootRef.current;
    return attachWorldMapMotion({
      root,
      svg: root.querySelector('svg'),
      canvas: root.querySelector('canvas'),
      hero: root.closest('.yh-hero'),
    });
  }, []);

  return (
    <div className='yh-world-map' ref={rootRef} aria-hidden='true'>
      <WorldMapArt />
      <canvas className='yh-world-map-canvas' />
    </div>
  );
}
