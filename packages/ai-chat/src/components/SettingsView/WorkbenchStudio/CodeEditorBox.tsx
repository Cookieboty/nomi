import { t } from '@nomi-ai/ui';
import React, { forwardRef, useImperativeHandle, useRef, useState } from 'react';

import styles from './WorkbenchStudioSection.module.css';

export interface CodeEditorBoxHandle {
  insertAtCursor: (snippet: string) => void;
}

export interface CodeEditorBoxProps {
  value: string;
  onChange: (next: string) => void;
  placeholder?: string;
  ariaLabel: string;
  disabled?: boolean;
  syntax?: 'glsl' | 'html' | 'prompt';
  testId?: string;
}

export const CodeEditorBox = forwardRef<CodeEditorBoxHandle, CodeEditorBoxProps>(
  function CodeEditorBox(
    { value, onChange, placeholder, ariaLabel, disabled = false, syntax = 'prompt', testId },
    ref,
  ) {
    void syntax;
    const textareaRef = useRef<HTMLTextAreaElement>(null);
    const [tabBypass, setTabBypass] = useState(false);

    useImperativeHandle(
      ref,
      () => ({
        insertAtCursor: (snippet: string) => {
          const el = textareaRef.current;
          if (!el || disabled) {
            const sep = value && !value.endsWith('\n') ? '\n' : '';
            onChange(`${value}${sep}${snippet}`);
            return;
          }
          const start = typeof el.selectionStart === 'number' ? el.selectionStart : value.length;
          const end = typeof el.selectionEnd === 'number' ? el.selectionEnd : value.length;
          const before = value.slice(0, start);
          const after = value.slice(end);
          const needsLeadingNewline = before.length > 0 && !before.endsWith('\n');
          const prefix = needsLeadingNewline ? '\n' : '';
          const inserted = `${prefix}${snippet}`;
          const next = `${before}${inserted}${after}`;
          onChange(next);
          const caret = start + inserted.length;
          requestAnimationFrame(() => {
            el.focus();
            el.setSelectionRange(caret, caret);
          });
        },
      }),
      [value, onChange, disabled],
    );

    const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
      if (e.key === 'Escape') {
        setTabBypass(true);
        return;
      }
      if (e.key === 'Tab' && !tabBypass && !disabled) {
        e.preventDefault();
        const el = e.currentTarget;
        const start = el.selectionStart ?? value.length;
        const end = el.selectionEnd ?? value.length;
        if (e.shiftKey) {
          const lineStart = value.lastIndexOf('\n', Math.max(0, start - 1)) + 1;
          const lineSlice = value.slice(lineStart, start);
          const removeLen = lineSlice.startsWith('  ') ? 2 : lineSlice.startsWith('\t') ? 1 : 0;
          if (removeLen > 0) {
            const next = value.slice(0, lineStart) + value.slice(lineStart + removeLen);
            onChange(next);
            const nextPos = Math.max(lineStart, start - removeLen);
            requestAnimationFrame(() => el.setSelectionRange(nextPos, nextPos));
          }
          return;
        }
        const next = `${value.slice(0, start)}  ${value.slice(end)}`;
        onChange(next);
        const nextPos = start + 2;
        requestAnimationFrame(() => el.setSelectionRange(nextPos, nextPos));
        return;
      }
      if (tabBypass && e.key !== 'Shift') {
        setTabBypass(false);
      }
    };

    return (
      <div className={styles.codeEditorWrap}>
        <textarea
          ref={textareaRef}
          className={styles.codeArea}
          value={value}
          placeholder={placeholder}
          aria-label={ariaLabel}
          disabled={disabled}
          data-testid={testId}
          spellCheck={false}
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={handleKeyDown}
          onBlur={() => setTabBypass(false)}
        />
        <div className={styles.codeEditorMeta}>
          <span className={styles.cardSub}>
            {tabBypass
              ? t('ui.workbench.code-editor-focus-released')
              : t('ui.workbench.code-editor-hint')}
          </span>
        </div>
      </div>
    );
  },
);
