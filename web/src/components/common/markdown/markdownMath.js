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

// Process prose separately so TeX delimiters in code samples are always literal.
function mapProse(text, transform) {
  const result = [];
  let start = 0;
  let fence;
  const fenceLines = /^ {0,3}(`{3,}|~{3,})([^\n]*)/gm;
  const appendProse = (end) => {
    const prose = text.slice(start, end);
    let last = 0;
    // CommonMark code spans close with a backtick run of exactly the same length.
    for (const span of prose.matchAll(
      /(?<!`)(`+)(?!`)[\s\S]*?(?<!`)\1(?!`)/g,
    )) {
      result.push(transform(prose.slice(last, span.index)), span[0]);
      last = span.index + span[0].length;
    }
    result.push(transform(prose.slice(last)));
  };
  for (const match of text.matchAll(fenceLines)) {
    const [, marker, rest] = match;
    if (fence) {
      if (marker.startsWith(fence) && !rest.trim()) {
        const end = match.index + match[0].length;
        result.push(text.slice(start, end));
        start = end;
        fence = undefined;
      }
    } else if (marker[0] === '~' || !rest.includes('`')) {
      appendProse(match.index);
      start = match.index;
      fence = marker;
    }
  }
  if (fence) result.push(text.slice(start));
  else appendProse(text.length);
  return result.join('');
}

// A single-dollar opener must touch its content. A closing dollar cannot
// follow whitespace or precede a digit (the second price in "$19.99–$29.99").
// Consume escapes and unmatched dollars too, so a later formula can coexist
// with literal prices in the same remark-math document.
const delimiters =
  /\\\[([\s\S]+?)\\\]|\\\(([^\n]+?)\\\)|\$\$([\s\S]+?)\$\$|(€\/\$|[$¥￥€£](?:(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?)(?:\/(?!\d)[^\s,，。；;!?！？、()（）\[\]{}]*)?)(?!\/\d)(?=$|[\s\p{P}])|\$(?![\s$])((?:\\[^\n]|[^\\$\n])+?)(?<!\s)\$(?![\d$])|\\[^\n]|\$+/gu;

export function prepareMarkdownMath(text) {
  if (typeof text !== 'string') return { source: '', hasMath: false };
  if (!/\$|\\[[(]/.test(text)) return { source: text, hasMath: false };
  let hasMath = false;
  const source = mapProse(text, (prose) =>
    prose.replace(
      delimiters,
      (token, bracket, paren, display, currency, inline, offset) => {
        const expression = bracket ?? paren ?? display ?? inline;
        if (currency) return token.replace(/\$/g, '\\$');
        if (!expression?.trim())
          return token.startsWith('$') ? token.replace(/\$/g, '\\$') : token;
        hasMath = true;
        if (paren !== undefined) return `$${paren}$`;
        // remark-math requires the opening and closing fences on separate lines
        // for display mode. Preserve embedded double-dollar text in a paragraph.
        if (
          bracket !== undefined ||
          (display !== undefined &&
            (offset === 0 || prose[offset - 1] === '\n') &&
            (offset + token.length === prose.length ||
              prose[offset + token.length] === '\n'))
        )
          return `\n$$\n${expression.trim()}\n$$\n`;
        return token;
      },
    ),
  );
  return { source: hasMath ? source : text, hasMath };
}

export function hasMathExpression(text) {
  return prepareMarkdownMath(text).hasMath;
}
