// @vitest-environment happy-dom
import { readFileSync } from 'node:fs';

import { repoPath } from '@nomi-ai/repo-paths';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const scriptSource = readFileSync(
  repoPath('apps/desktop-go/internal/ai/runtime/igtools/browser_page.js'),
  'utf8',
);

type PageOp = Record<string, unknown>;
type PageResp = {
  url?: string;
  title?: string;
  text?: string;
  truncated?: boolean;
  error?: string;
  done?: boolean;
  handoff?: boolean;
  transfer?: string;
  target?: Record<string, unknown>;
  rect?: { x: number; y: number; width: number; height: number };
  elements?: Array<{
    ref: string;
    tag: string;
    role: string;
    label: string;
    options?: string[];
    transfer?: string;
    href?: string;
    rect?: { x: number; y: number; width: number; height: number };
  }>;
};

function runPage(op: PageOp): PageResp {
  const fn = new Function(`${scriptSource}\nreturn browserPage;`)() as (arg: PageOp) => string;
  return JSON.parse(fn(op)) as PageResp;
}

describe('browser_page.js runtime script', () => {
  beforeEach(() => {
    (window as unknown as { happyDOM?: { setURL: (u: string) => void } }).happyDOM?.setURL(
      'https://example.com/tasks',
    );
    document.title = 'Task Board';
    document.body.innerHTML = '';
    delete (window as unknown as { __nomiRefs?: unknown }).__nomiRefs;
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(
      () =>
        ({
          x: 10,
          y: 20,
          left: 10,
          top: 20,
          right: 110,
          bottom: 50,
          width: 100,
          height: 30,
          toJSON: () => ({}),
        }) as DOMRect,
    );
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', {
      configurable: true,
      value: vi.fn(),
    });
    if (!('label' in HTMLOptionElement.prototype)) {
      Object.defineProperty(HTMLOptionElement.prototype, 'label', {
        configurable: true,
        get() {
          return (
            (this as HTMLOptionElement).getAttribute('label') ??
            (this as HTMLOptionElement).text ??
            ''
          );
        },
      });
    }
    vi.spyOn(window, 'getComputedStyle').mockImplementation(
      () => ({ visibility: 'visible', opacity: '1' }) as CSSStyleDeclaration,
    );
  });

  afterEach(() => {
    vi.restoreAllMocks();
    document.body.innerHTML = '';
    delete (window as unknown as { __nomiRefs?: unknown }).__nomiRefs;
  });

  it('reads snapshot refs, filters sensitive inputs, and completes inspect -> click/type/select/submit', () => {
    document.body.innerHTML = `
      <form id="task-form" action="https://example.com/save">
        <input id="title" type="text" aria-label="Task Title" />
        <button id="pw" type="button" aria-label="Secret Password">Password</button>
        <select id="priority" aria-label="Priority">
          <option value="low">Low</option>
          <option value="high">High</option>
        </select>
        <button id="go" type="button">Save Task</button>
      </form>
    `;
    const form = document.getElementById('task-form') as HTMLFormElement;
    const titleInput = document.getElementById('title') as HTMLInputElement;
    const selectEl = document.getElementById('priority') as HTMLSelectElement;
    const buttonEl = document.getElementById('go') as HTMLButtonElement;

    const clicks = vi.fn();
    const submits = vi.fn((e: Event) => e.preventDefault());
    buttonEl.addEventListener('click', clicks);
    form.addEventListener('submit', submits);
    form.requestSubmit = () => {
      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    };

    const page = runPage({
      action: 'read',
      snapshot: 'abc123def456',
      offset: 0,
      limit: 500,
      url: 'https://example.com/tasks',
    });
    expect(page.error).toBeUndefined();
    expect(page.elements?.map((el) => el.label)).toEqual(['Task Title', 'Priority', 'Save Task']);

    const [titleRef, selectRef, buttonRef] = page.elements!.map((el) => el.ref);

    Object.defineProperty(document, 'elementFromPoint', {
      configurable: true,
      value: () => titleInput,
    });
    const inspectTitle = runPage({
      action: 'inspect',
      url: 'https://example.com/tasks',
      ref: titleRef,
    });
    expect(inspectTitle.target).toBeTruthy();
    expect(inspectTitle.target).not.toHaveProperty('rect');
    expect(inspectTitle.rect).toEqual({ x: 10, y: 20, width: 100, height: 30 });

    const typed = runPage({
      action: 'type',
      url: 'https://example.com/tasks',
      ref: titleRef,
      expected: JSON.stringify(inspectTitle.target),
      until: Date.now() + 5000,
      text: 'Prepare Q4 review',
      submit: true,
    });
    expect(typed).toEqual({ done: true, actualValue: 'Prepare Q4 review' });
    expect(titleInput.value).toBe('Prepare Q4 review');
    expect(submits).toHaveBeenCalledTimes(1);

    // Re-read after mutation (since action deletes __nomiRefs) and select option + click button
    const page2 = runPage({
      action: 'read',
      snapshot: 'fedcba654321',
      offset: 0,
      limit: 500,
      url: 'https://example.com/tasks',
    });
    Object.defineProperty(document, 'elementFromPoint', {
      configurable: true,
      value: () => selectEl,
    });
    const inspectSelect = runPage({
      action: 'inspect',
      url: 'https://example.com/tasks',
      ref: page2.elements![1]!.ref,
    });
    const selected = runPage({
      action: 'type',
      url: 'https://example.com/tasks',
      ref: page2.elements![1]!.ref,
      expected: JSON.stringify(inspectSelect.target),
      until: Date.now() + 5000,
      text: 'High',
      submit: false,
    });
    expect(selected).toEqual({ done: true, actualValue: 'high' });
    expect(selectEl.value).toBe('high');

    const page3 = runPage({
      action: 'read',
      snapshot: '111222333444',
      offset: 0,
      limit: 500,
      url: 'https://example.com/tasks',
    });
    Object.defineProperty(document, 'elementFromPoint', {
      configurable: true,
      value: () => buttonEl,
    });
    const inspectBtn = runPage({
      action: 'inspect',
      url: 'https://example.com/tasks',
      ref: page3.elements![2]!.ref,
    });
    const clicked = runPage({
      action: 'click',
      url: 'https://example.com/tasks',
      ref: page3.elements![2]!.ref,
      expected: JSON.stringify(inspectBtn.target),
      until: Date.now() + 5000,
    });
    expect(clicked).toEqual({ done: true });
    expect(clicks).toHaveBeenCalledTimes(1);
    void selectRef;
    void buttonRef;
  });

  it('rejects obscured, stale, and transfer targets appropriately', () => {
    document.body.innerHTML = `
      <button id="btn">Submit</button>
      <div id="modal">Modal</div>
      <input id="file" type="file" aria-label="Attachment" />
      <a id="dl" href="https://example.com/report.pdf" download>Download Report</a>
    `;
    const btn = document.getElementById('btn') as HTMLButtonElement;
    const modal = document.getElementById('modal') as HTMLDivElement;

    const page = runPage({
      action: 'read',
      snapshot: 'aabbccddeeff',
      offset: 0,
      limit: 500,
      url: 'https://example.com/tasks',
    });
    const [btnRef, fileRef, dlRef] = page.elements!.map((el) => el.ref);

    // Transfer handoff for file input and download link
    expect(runPage({ action: 'inspect', url: 'https://example.com/tasks', ref: fileRef })).toEqual({
      url: 'https://example.com/tasks',
      handoff: true,
      transfer: 'upload',
    });
    // Re-read since transfer cleared __nomiRefs
    const page2 = runPage({
      action: 'read',
      snapshot: 'aabbccddeef0',
      offset: 0,
      limit: 500,
      url: 'https://example.com/tasks',
    });
    expect(
      runPage({
        action: 'inspect',
        url: 'https://example.com/tasks',
        ref: page2.elements![2]!.ref,
      }),
    ).toEqual({
      url: 'https://example.com/tasks',
      rect: { x: 10, y: 20, width: 100, height: 30 },
      target: {
        tag: 'a',
        role: '',
        label: 'Download Report',
        destination: 'https://example.com/report.pdf',
      },
    });

    // Obscured element check
    const page3 = runPage({
      action: 'read',
      snapshot: 'aabbccddeef1',
      offset: 0,
      limit: 500,
      url: 'https://example.com/tasks',
    });
    const liveBtnRef = page3.elements![0]!.ref;
    const inspected = runPage({
      action: 'inspect',
      url: 'https://example.com/tasks',
      ref: liveBtnRef,
    });
    Object.defineProperty(document, 'elementFromPoint', {
      configurable: true,
      value: () => modal,
    });
    expect(
      runPage({
        action: 'click',
        url: 'https://example.com/tasks',
        ref: liveBtnRef,
        expected: JSON.stringify(inspected.target),
        until: Date.now() + 5000,
      }),
    ).toEqual({ error: 'obscured' });

    // Stale when label mutates or until expires
    Object.defineProperty(document, 'elementFromPoint', {
      configurable: true,
      value: () => btn,
    });
    expect(
      runPage({
        action: 'click',
        url: 'https://example.com/tasks',
        ref: liveBtnRef,
        expected: JSON.stringify(inspected.target),
        until: Date.now() - 10,
      }),
    ).toEqual({ error: 'stale' });
    btn.textContent = 'Changed';
    expect(
      runPage({
        action: 'click',
        url: 'https://example.com/tasks',
        ref: liveBtnRef,
        expected: JSON.stringify(inspected.target),
        until: Date.now() + 5000,
      }),
    ).toEqual({ error: 'stale' });
    void btnRef;
    void dlRef;
  });

  it('triggers handoff without leaking text on password, captcha iframe, or login copy', () => {
    document.body.innerHTML = `<p>Secret account balance</p><input type="password" />`;
    expect(runPage({ action: 'read', snapshot: '123456123456', limit: 500 })).toEqual({
      url: 'https://example.com/tasks',
      handoff: true,
    });

    document.body.innerHTML = `<iframe src="about:blank" title="Captcha challenge"></iframe>`;
    expect(runPage({ action: 'probe' })).toEqual({
      url: 'https://example.com/tasks',
      handoff: true,
    });

    document.body.innerHTML = `<p>Please sign in to continue</p>`;
    Object.defineProperty(document.body, 'innerText', {
      configurable: true,
      value: 'Please sign in to continue',
    });
    expect(runPage({ action: 'probe' })).toEqual({
      url: 'https://example.com/tasks',
      handoff: true,
    });
  });
});
