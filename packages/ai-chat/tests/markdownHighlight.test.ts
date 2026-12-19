import { beforeAll, describe, expect, it } from 'vitest';

import { type HastNode, highlightCode, loadHighlighter } from '../src/utils/markdownHighlight';

function flattenText(nodes: HastNode[] | undefined): string {
  if (!nodes) return '';
  return nodes
    .map((node) => (node.type === 'text' ? (node.value ?? '') : flattenText(node.children)))
    .join('');
}

function findSpans(nodes: HastNode[] | undefined, className: string): HastNode[] {
  if (!nodes) return [];
  const out: HastNode[] = [];
  for (const node of nodes) {
    if (
      node.type === 'element' &&
      node.tagName === 'span' &&
      Array.isArray(node.properties?.className) &&
      node.properties.className.includes(className)
    ) {
      out.push(node);
    }
    out.push(...findSpans(node.children, className));
  }
  return out;
}

describe('markdownHighlight', () => {
  beforeAll(async () => {
    await loadHighlighter();
  });

  it('decodes HTML entities in a single pass without double-decoding', () => {
    const nodes = highlightCode('html', '<div>&amp;lt;script&amp;gt;</div>');
    expect(nodes).toBeDefined();
    expect(flattenText(nodes)).toBe('<div>&amp;lt;script&amp;gt;</div>');

    const literalEntity = highlightCode('html', '<div>&lt;script&gt;</div>');
    expect(flattenText(literalEntity)).toBe('<div>&lt;script&gt;</div>');
  });

  it('preserves out-of-range numeric character references instead of throwing', () => {
    const nodes = highlightCode('html', '<p>&#9999999; &#x110000; &#xD800;</p>');
    expect(nodes).toBeDefined();
    expect(flattenText(nodes)).toBe('<p>&#9999999; &#x110000; &#xD800;</p>');
  });

  it('preserves nested language-* spans when highlighting embedded script blocks', () => {
    const nodes = highlightCode('html', '<script>const x = 1;</script>');
    expect(nodes).toBeDefined();
    const jsSpans = findSpans(nodes, 'language-javascript');
    expect(jsSpans.length).toBeGreaterThan(0);
    expect(flattenText(jsSpans)).toBe('const x = 1;');
    expect(flattenText(nodes)).toBe('<script>const x = 1;</script>');
  });

  it('skips highlighting oversized code blocks', () => {
    const huge = 'const x = 1;\n'.repeat(8_000);
    expect(huge.length).toBeGreaterThan(100_000);
    expect(highlightCode('javascript', huge)).toBeUndefined();
  });
});
