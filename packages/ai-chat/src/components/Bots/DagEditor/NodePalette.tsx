import { t, useLocale } from '@nomi-ai/ui';
import React, { useMemo, useState } from 'react';

import styles from './NodePalette.module.css';
import { NODE_CATALOG, type DagNodeType, type NodeCategory } from './types';

const CATEGORY_ORDER: Array<{ key: NodeCategory; labelKey: string }> = [
  { key: 'trigger', labelKey: 'ui.bots.cat-trigger' },
  { key: 'flow', labelKey: 'ui.bots.cat-flow' },
  { key: 'intelligence', labelKey: 'ui.bots.cat-intelligence' },
  { key: 'state', labelKey: 'ui.bots.cat-state' },
];

export const DND_NODE_MIME = 'application/x-nomi-bot-node';

export const NodePalette: React.FC<{
  onInsertNode: (type: DagNodeType) => void;
}> = ({ onInsertNode }) => {
  useLocale();
  const [query, setQuery] = useState('');

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return NODE_CATALOG;
    return NODE_CATALOG.filter(
      (n) =>
        n.type.includes(q) ||
        n.defaultLabel.toLowerCase().includes(q) ||
        String(t(n.titleKey)).toLowerCase().includes(q),
    );
  }, [query]);

  return (
    <aside className={styles.palette} aria-label={t('ui.bots.node-palette')}>
      <input
        type="search"
        aria-label={t('ui.bots.search-nodes')}
        className={styles.search}
        placeholder={t('ui.bots.search-nodes')}
        value={query}
        onChange={(e) => setQuery(e.target.value)}
      />
      {CATEGORY_ORDER.map((cat) => {
        const items = filtered.filter((n) => n.category === cat.key);
        if (items.length === 0) return null;
        return (
          <div key={cat.key}>
            <div className={styles.groupTitle}>{t(cat.labelKey)}</div>
            {items.map((item) => (
              <button
                key={item.type}
                type="button"
                className={styles.item}
                draggable
                onDragStart={(e) => {
                  e.dataTransfer.setData(DND_NODE_MIME, item.type);
                  e.dataTransfer.effectAllowed = 'move';
                }}
                onClick={() => onInsertNode(item.type)}
              >
                <span>{t(item.titleKey)}</span>
                <span className={styles.typeTag}>{item.type}</span>
              </button>
            ))}
          </div>
        );
      })}
    </aside>
  );
};
