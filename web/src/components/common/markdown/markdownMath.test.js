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

import { describe, expect, it } from 'bun:test';
import { hasMathExpression, prepareMarkdownMath } from './markdownMath.js';

describe('hasMathExpression', () => {
  it('rejects missing input and ordinary prices', () => {
    expect(hasMathExpression(undefined)).toBe(false);
    expect(hasMathExpression(null)).toBe(false);
    expect(hasMathExpression('')).toBe(false);
    expect(
      hasMathExpression('Plans start at $19.99 and $29.99 per month'),
    ).toBe(false);
    expect(hasMathExpression('The plan costs $19.99 per month')).toBe(false);
    expect(hasMathExpression('Price $19.99 ($USD)')).toBe(false);
  });

  it('detects supported inline and display math', () => {
    expect(hasMathExpression('$a+b$')).toBe(true);
    expect(hasMathExpression('Energy is $E = mc^2$ and $x_1 + x_2 = 1$')).toBe(
      true,
    );
    expect(hasMathExpression('$$\\int_0^1 x^2 dx$$')).toBe(true);
    expect(hasMathExpression('\\(x^2\\)')).toBe(true);
    expect(hasMathExpression('\\[a+b\\]')).toBe(true);
    expect(hasMathExpression('Prices $19.99 and $29.99; equation $x=1$')).toBe(
      true,
    );
    const mixed = prepareMarkdownMath(
      'Prices $19.99 and $29.99; equation $x=1$',
    );
    expect(mixed.source).toContain('\\$19.99 and \\$29.99');
    expect(mixed.source).toContain('$x=1$');
    for (const [source, currency] of [
      ['价格$19.99，其中$x=1$', '\\$19.99'],
      ['套餐 $19.99，按$x+y$计费', '\\$19.99'],
      ['Cost is $19.99 ($x$ units)', '\\$19.99'],
    ]) {
      const prepared = prepareMarkdownMath(source);
      expect(prepared.hasMath).toBe(true);
      expect(prepared.source).toContain(currency);
      expect(prepared.source).toMatch(/\$x(?:=1\$|\+y\$|\$)/);
    }
    const mixedUnit = prepareMarkdownMath('金额 $1,200/月，公式 $x$');
    expect(mixedUnit.source).toContain('\\$1,200/月');
    expect(mixedUnit.source).toContain('$x$');
  });

  it('accepts simple variables, numbers and commands without requiring an operator', () => {
    for (const text of [
      '$x$',
      '$0$',
      '$2x+1$',
      '$1/2$',
      '$x-y$',
      '$f(x)$',
      '$\\alpha$',
    ])
      expect(hasMathExpression(text)).toBe(true);
    for (const text of [
      '$5–$10',
      '$19.99/$29.99',
      '$ 5 and $ 9',
      '$unfinished',
      '\\$x=2\\$',
    ])
      expect(hasMathExpression(text)).toBe(false);
    expect(prepareMarkdownMath('At $2, use $x=1$.').source).toBe(
      'At \\$2, use $x=1$.',
    );
  });

  it('keeps code samples and incomplete fences literal when math exists elsewhere', () => {
    const code = '~~~js\nconst tex = "\\\\(x\\\\)";\n~~~\n`$x$`';
    expect(prepareMarkdownMath(code + '\n\\(t+1\\)').source).toBe(
      code + '\n$t+1$',
    );
    expect(hasMathExpression('````js\n```\n$a+b$')).toBe(false);
    expect(hasMathExpression('\\\\(x\\\\)')).toBe(false);
    expect(hasMathExpression('$$$$')).toBe(false);
  });

  it('ignores inline and fenced code', () => {
    expect(hasMathExpression('`$a+b$`')).toBe(false);
    expect(hasMathExpression('`` `$a+b$` ``')).toBe(false);
    expect(hasMathExpression('```math\n$a+b$\n```')).toBe(false);
    expect(hasMathExpression('~~~\n\\[x^2\\]\n~~~')).toBe(false);
    expect(hasMathExpression('text `$a+b$` then $x=1$')).toBe(true);
  });
});
