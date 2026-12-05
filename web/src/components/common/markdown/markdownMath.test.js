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
  it('rejects missing input', () => {
    for (const input of [undefined, null, ''])
      expect(hasMathExpression(input)).toBe(false);
  });

  it.each([
    '$0.5$',
    '$3.14$',
    '$0.5x$',
    '$0$',
    '$x$',
    '$2x+1$',
    '$1/2$',
    '$1-x$',
    '$2*3$',
    '$2(x+1)$',
    '$100%$',
    '$1, 2, 3$',
    '$1 + 2 = 3$',
    '$0 < x < 1$',
    '$a+b$',
    '$x-y$',
    '$f(x)$',
    '$\\alpha$',
    '$x \\to y$',
    '$f([x_{1}])$',
    String.raw`$x + \$5$`,
    '概率为 $0.5$，且 $x = 1$',
    '当 $0 < x < 1$ 且 $y = 2$ 时',
    'Energy is $E = mc^2$ and $x_1 + x_2 = 1$',
  ])('preserves the complete inline formula in %s', (source) => {
    expect(prepareMarkdownMath(source)).toEqual({ source, hasMath: true });
  });

  it.each([
    ['价格$19.99，其中$x=1$', '价格\\$19.99，其中$x=1$'],
    ['套餐 $19.99，按$x+y$计费', '套餐 \\$19.99，按$x+y$计费'],
    ['Cost is $19.99 ($x$ units)', 'Cost is \\$19.99 ($x$ units)'],
    ['金额 $1,200/月，公式 $x$', '金额 \\$1,200/月，公式 $x$'],
    [
      'Prices $19.99 and $29.99; equation $x=1$',
      'Prices \\$19.99 and \\$29.99; equation $x=1$',
    ],
    ['At $2, use $x=1$.', 'At \\$2, use $x=1$.'],
    ['€/$; $x$', '€/\\$; $x$'],
    ['Cost $5 per item$x$', 'Cost \\$5 per item$x$'],
    ['Price $5（月）$x$', 'Price \\$5（月）$x$'],
    ['Price $5[USD$x$', 'Price \\$5[USD$x$'],
    ['Price $5{USD$x$', 'Price \\$5{USD$x$'],
    ['Price $5([)]$x$', 'Price \\$5([)]$x$'],
    [
      'Cost $19.99 ($USD) followed by $1-x$',
      'Cost \\$19.99 (\\$USD) followed by $1-x$',
    ],
    ['价格$19.99/$29.99，概率 $0.5$', '价格\\$19.99/\\$29.99，概率 $0.5$'],
    [String.raw`Cost \$5 and $x$`, String.raw`Cost \$5 and $x$`],
    [String.raw`Cost $5; \(x\) and $y$`, String.raw`Cost \$5; $x$ and $y$`],
  ])('escapes only literal dollars in %s', (input, source) => {
    expect(prepareMarkdownMath(input)).toEqual({ source, hasMath: true });
  });

  it.each([
    'Price $19.99 ($USD)',
    'Plans start at $19.99 and $29.99 per month',
    'The plan costs $19.99 per month',
    '价格$19.99/月，起购$9.99',
    '$5–$10',
    '$19.99/$29.99',
    '$ 5 and $ 9',
    '$unfinished',
    '\\$x=2\\$',
    '$x $',
    '$a\nb$',
    '$a\r\nb$',
    '$5 to $29.99',
    '$5 and tax$',
    '$5 or tax$',
    '$5 to go$',
    '$5 from here$',
    '$unit cost varies$',
    '$unit price varies$',
    '$this is a test$',
    '$hello world$',
    '$2［x］$',
    '$x$2',
    '`$E=mc^2$`',
    '```math\n$E=mc^2$\n```',
  ])('leaves literal Markdown unchanged in %s', (source) => {
    expect(prepareMarkdownMath(source)).toEqual({ source, hasMath: false });
  });

  it('normalizes explicit math delimiters', () => {
    expect(prepareMarkdownMath('\\(x^2\\)').source).toBe('$x^2$');
    expect(prepareMarkdownMath('\\[a+b\\]').source).toBe('\n$$\na+b\n$$\n');
    expect(prepareMarkdownMath('$$\\int_0^1 x^2 dx$$').source).toBe(
      '\n$$\n\\int_0^1 x^2 dx\n$$\n',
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
