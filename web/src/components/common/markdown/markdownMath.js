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

const closingBracket = { '(': ')', '[': ']', '{': '}' };
// Han text, CJK punctuation and the fullwidth punctuation ranges.
const cjkProse =
  /[\p{Script=Han}\u3000-\u303f\uff01-\uff0f\uff1a-\uff20\uff3b-\uff40\uff5b-\uff65]/u;
const englishProse =
  /(?:^|\s)(?:and|or|to|per|from|costs?|prices?|the|this|that|is|are|with|for)(?=\s|$)|(?:^|\s)[a-z]{3,}\s+[a-z]{3,}(?=[\s.,;:!?]|$)/i;
// Try the next unescaped dollar on the same line. A failed pair consumes
// nothing, so its would-be closer can still open a later formula.
function inlineMathEnd(text, start) {
  if (/\s/.test(text.charAt(start))) return -1;
  const expected = [];
  for (let i = start; i < text.length; i++) {
    const char = text[i];
    if (char === '\n' || char === '\r') break;
    if (char === '\\') {
      // An explicit TeX opener starts its own token. Other escapes (including
      // \$ and escaped brackets) are part of this candidate.
      if (/[\r\n[(]/.test(text.charAt(i + 1))) break;
      i++;
      continue;
    }
    if (char === '$') {
      if (i === start || expected.length || /[\d$]/.test(text.charAt(i + 1)))
        break;
      const expression = text.slice(start, i);
      if (
        /\s/.test(text[i - 1]) ||
        cjkProse.test(expression) ||
        englishProse.test(expression)
      )
        break;
      return i + 1;
    }
    if (closingBracket[char]) expected.push(closingBracket[char]);
    else if (')]}'.includes(char) && expected.pop() !== char) break;
  }
  return -1;
}

export function prepareMarkdownMath(text) {
  if (typeof text !== 'string') return { source: '', hasMath: false };
  if (!/\$|\\[[(]/.test(text)) return { source: text, hasMath: false };
  let hasMath = false;
  const source = mapProse(text, (prose) => {
    // Only explicit math and escapes are complete tokens. Decide what a
    // single dollar means from the whole candidate, before consuming a price.
    const tokens =
      /\\\[([\s\S]+?)\\\]|\\\(([^\r\n]+?)\\\)|\$\$([\s\S]+?)\$\$|€\/\$|\\[^\r\n]|\$+/g;
    const priceAmount = /\d+(?:,\d{3})*(?:\.\d+)?(?:\/\p{L}+)?/uy;
    const parts = [];
    let end = 0;
    let match;
    while ((match = tokens.exec(prose)) !== null) {
      const [token, bracket, paren, display] = match;
      parts.push(prose.slice(end, match.index));
      end = tokens.lastIndex;
      if (token === '$') {
        const close = inlineMathEnd(prose, end);
        if (close !== -1) {
          end = close;
          parts.push(prose.slice(match.index, end));
          hasMath = true;
        } else {
          priceAmount.lastIndex = end;
          if (priceAmount.test(prose)) end = priceAmount.lastIndex;
          parts.push('\\$', prose.slice(match.index + 1, end));
        }
        tokens.lastIndex = end;
        continue;
      }

      const expression = bracket ?? paren ?? display;
      if (!expression?.trim()) {
        // Keep existing Markdown escapes (including \$), escaping only raw
        // dollar runs and the literal currency notation €/$.
        parts.push(
          token.startsWith('\\') ? token : token.replace(/\$/g, '\\$'),
        );
        continue;
      }
      hasMath = true;
      if (paren !== undefined) parts.push(`$${paren}$`);
      // remark-math needs separate fence lines for display mode. Keep double
      // dollars embedded in a paragraph in their original inline form.
      else if (
        bracket !== undefined ||
        ((match.index === 0 || prose[match.index - 1] === '\n') &&
          (end === prose.length || prose[end] === '\n'))
      )
        parts.push(`\n$$\n${expression.trim()}\n$$\n`);
      else parts.push(token);
    }
    parts.push(prose.slice(end));
    return parts.join('');
  });
  return { source: hasMath ? source : text, hasMath };
}

export function hasMathExpression(text) {
  return prepareMarkdownMath(text).hasMath;
}
