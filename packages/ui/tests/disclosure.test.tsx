import fs from 'node:fs';
import path from 'node:path';

import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it } from 'vitest';

import { Disclosure } from '../src';

afterEach(cleanup);

describe('Disclosure', () => {
  it('toggles with aria-expanded and keeps the body in the DOM while collapsed', () => {
    render(
      <Disclosure summary="详情" bodyClassName="custom-body" data-testid="d">
        <pre>堆栈</pre>
      </Disclosure>,
    );
    expect(document.querySelector('details')).toBeNull();
    const btn = screen.getByRole('button', { name: '详情' });
    const body = document.getElementById(btn.getAttribute('aria-controls')!)!;
    expect(btn.getAttribute('aria-expanded')).toBe('false');
    expect(body.hidden).toBe(true);
    expect(body.classList.contains('custom-body')).toBe(true);
    expect(screen.getByTestId('d').textContent).toContain('堆栈');
    fireEvent.click(btn);
    expect(btn.getAttribute('aria-expanded')).toBe('true');
    expect(body.hidden).toBe(false);
    expect(screen.getByTestId('d').hasAttribute('data-open')).toBe(true);
  });

  it('defines [hidden] display:none rule in controls.css so custom bodyClassName display does not leak', () => {
    const css = fs.readFileSync(path.resolve(__dirname, '../src/styles/controls.css'), 'utf8');
    expect(css).toMatch(/\.cd-disclosure__body\[hidden\]\s*\{[^}]*display:\s*none\s*!important/);
  });

  it('defaultOpen starts expanded', () => {
    render(
      <Disclosure summary="来源" defaultOpen>
        x
      </Disclosure>,
    );
    expect(screen.getByRole('button', { name: '来源' }).getAttribute('aria-expanded')).toBe('true');
  });
});
