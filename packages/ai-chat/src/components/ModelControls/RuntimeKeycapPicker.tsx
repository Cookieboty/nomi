/**
 * 底座选择页（棱镜切面键帽矩阵）：取代通用单列 Select，将 Nomi 内置底座（置顶 Hero 键帽）与
 * 本机已安装的 CLI 底座排列为 2 列立体光学键帽矩阵，一眼可见且无需滚动条。
 */
import { Icon } from '@nomi-ai/ui';
import { IconCheck as Check, IconChevronLeft as ChevronLeft } from '@tabler/icons-react';
import React, { useRef } from 'react';

import { usePrismRim } from '../../hooks/usePrismRim';

import styles from './index.module.css';
import type { ModelChoiceSource } from './ModelChoicePage';
import gridStyles from './RuntimeKeycapPicker.module.css';

export interface RuntimeKeycapPickerProps {
  source: ModelChoiceSource;
  prefix: string;
  onBack: () => void;
  onChange: (value: string) => void;
  onOpenChange: (open: boolean) => void;
}

export const RuntimeKeycapPicker: React.FC<RuntimeKeycapPickerProps> = ({
  source,
  prefix,
  onBack,
  onChange,
  onOpenChange,
}) => {
  const wellRim = usePrismRim<HTMLDivElement>();
  const btnRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const options = source.options;

  const focusOffset = (fromIndex: number, step: 1 | -1) => {
    const total = options.length;
    for (let i = 1; i <= total; i++) {
      const idx = (fromIndex + step * i + total) % total;
      if (!options[idx]?.disabled) {
        btnRefs.current[idx]?.focus();
        return;
      }
    }
  };

  const focusEdge = (fromEnd: boolean) => {
    const total = options.length;
    for (let i = 0; i < total; i++) {
      const idx = fromEnd ? total - 1 - i : i;
      if (!options[idx]?.disabled) {
        btnRefs.current[idx]?.focus();
        return;
      }
    }
  };

  const handleKeyDown = (e: React.KeyboardEvent, index: number) => {
    switch (e.key) {
      case 'Escape':
        e.preventDefault();
        e.stopPropagation();
        onOpenChange(false);
        return;
      case 'ArrowRight':
      case 'ArrowDown':
        e.preventDefault();
        focusOffset(index, 1);
        return;
      case 'ArrowLeft':
      case 'ArrowUp':
        e.preventDefault();
        focusOffset(index, -1);
        return;
      case 'Home':
        e.preventDefault();
        focusEdge(false);
        return;
      case 'End':
        e.preventDefault();
        focusEdge(true);
        return;
    }
  };

  return (
    <div className={gridStyles.root}>
      <div className={gridStyles.head}>
        <button
          type="button"
          className={styles.back}
          data-testid={`${prefix}-back`}
          onClick={onBack}
        >
          <Icon icon={ChevronLeft} size={14} />
          {source.title}
        </button>
        {source.rowValue && (
          <span className={gridStyles.activePill}>
            <span className={gridStyles.liveDot} aria-hidden="true" />
            <span className={gridStyles.activePillText}>{source.rowValue}</span>
          </span>
        )}
      </div>

      {typeof source.header === 'function' ? source.header({ toEffort: onBack }) : source.header}

      <div
        ref={wellRim.ref}
        className={gridStyles.well}
        role="listbox"
        aria-label={source.title}
        data-testid={`${prefix}-picker`}
        tabIndex={-1}
        onPointerMove={wellRim.onPointerMove}
        onPointerLeave={wellRim.onPointerLeave}
      >
        <div className={gridStyles.grid}>
          {options.map((opt, idx) => {
            const isHero = opt.value === 'api';
            const selected = opt.value === source.value;
            const cls = [
              gridStyles.keycap,
              isHero ? gridStyles.keycapHero : '',
              selected ? gridStyles.keycapSelected : '',
            ]
              .filter(Boolean)
              .join(' ');
            return (
              <button
                key={opt.value}
                ref={(el) => {
                  btnRefs.current[idx] = el;
                }}
                type="button"
                role="option"
                className={cls}
                aria-selected={selected}
                aria-disabled={opt.disabled ? 'true' : undefined}
                data-testid={opt.testId}
                data-hero={isHero ? '1' : undefined}
                onClick={() => {
                  if (opt.disabled) return;
                  onChange(opt.value);
                }}
                onKeyDown={(e) => handleKeyDown(e, idx)}
              >
                <span
                  className={`${gridStyles.iconTile} ${isHero ? gridStyles.heroIconTile : ''}`}
                  aria-hidden="true"
                >
                  {opt.icon}
                </span>
                <span className={gridStyles.meta}>
                  <span className={gridStyles.titleRow}>
                    <span className={gridStyles.title}>{opt.label}</span>
                  </span>
                  {opt.description && (
                    <span className={isHero ? gridStyles.heroSub : gridStyles.sub}>
                      {opt.description}
                    </span>
                  )}
                </span>
                {selected && (
                  <span className={gridStyles.checkBadge} aria-hidden="true">
                    <Icon icon={Check} size={11} />
                  </span>
                )}
              </button>
            );
          })}
        </div>
      </div>

      {source.footer}
    </div>
  );
};
