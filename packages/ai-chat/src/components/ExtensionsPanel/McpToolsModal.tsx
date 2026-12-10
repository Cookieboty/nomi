import { Badge, EmptyState, Icon, Input, Modal, SegmentedControl, t as tr } from '@nomi-ai/ui';
import { IconSearch as Search, IconTool as Tool } from '@tabler/icons-react';
import React, { useMemo, useState } from 'react';

import type { McpStatus, McpTool } from '../../services/extClient';

import styles from './McpToolsModal.module.css';

export interface McpToolServerSummary {
  id: string;
  name: string;
  status?: McpStatus;
  tools: McpTool[];
}

type ToolFilter = 'all' | 'readonly' | 'write';

export interface McpToolsModalProps {
  serverId: string | null;
  servers: readonly McpToolServerSummary[];
  onClose: () => void;
}

export const McpToolsModal: React.FC<McpToolsModalProps> = ({ serverId, servers, onClose }) => {
  const [query, setQuery] = useState('');
  const [filter, setFilter] = useState<ToolFilter>('all');

  const server = useMemo(
    () => (serverId ? (servers.find((s) => s.id === serverId) ?? null) : null),
    [serverId, servers],
  );

  const stats = useMemo(() => {
    const tools = server?.tools ?? [];
    const readOnly = tools.filter((tool) => tool.readOnly).length;
    const write = tools.length - readOnly;
    return { total: tools.length, readOnly, write };
  }, [server]);

  const filtered = useMemo(() => {
    const tools = server?.tools ?? [];
    const needle = query.trim().toLowerCase();
    return tools.filter((tool) => {
      if (filter === 'readonly' && !tool.readOnly) return false;
      if (filter === 'write' && tool.readOnly) return false;
      if (!needle) return true;
      const shortName = tool.name.replace(`${server?.id ?? ''}__`, '').toLowerCase();
      const desc = tr(tool.description).toLowerCase();
      return shortName.includes(needle) || desc.includes(needle);
    });
  }, [filter, query, server]);

  return (
    <Modal
      open={server !== null}
      onClose={() => {
        setQuery('');
        setFilter('all');
        onClose();
      }}
      size="lg"
      title={server ? tr('ui.foundation.mcp-tools-modal-title', tr(server.name)) : ''}
      data-testid="mcp-tools-modal"
    >
      {server && (
        <div className={styles.wrap}>
          <div className={styles.statsRow}>
            <span className={styles.stats} data-testid="mcp-tools-stats">
              {tr('ui.foundation.mcp-tools-stats', stats.total, stats.readOnly, stats.write)}
            </span>
          </div>
          <div className={styles.controls}>
            <div className={styles.searchWrap}>
              <Icon icon={Search} size={14} className={styles.searchIcon} />
              <Input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={tr('ui.foundation.mcp-tools-search')}
                aria-label={tr('ui.foundation.mcp-tools-search')}
                className={styles.searchInput}
                data-testid="mcp-tools-search"
                autoFocus
              />
            </div>
            <SegmentedControl<ToolFilter>
              value={filter}
              onChange={setFilter}
              aria-label={tr('ui.foundation.tools')}
              data-testid="mcp-tools-filter"
              options={[
                {
                  value: 'all',
                  label: tr('ui.foundation.plugin-filter-all', stats.total),
                  testId: 'mcp-tools-filter-all',
                },
                {
                  value: 'readonly',
                  label: tr('ui.foundation.mcp-tools-filter-readonly', stats.readOnly),
                  testId: 'mcp-tools-filter-readonly',
                },
                {
                  value: 'write',
                  label: tr('ui.foundation.mcp-tools-filter-write', stats.write),
                  testId: 'mcp-tools-filter-write',
                },
              ]}
            />
          </div>
          {server.tools.length === 0 ? (
            <EmptyState
              icon={Tool}
              title={tr('ui.foundation.once-connected-the-server-s-tools-are-listed')}
              description={tr('ui.foundation.mcp-tools-empty-match-hint')}
            />
          ) : filtered.length === 0 ? (
            <EmptyState
              icon={Tool}
              title={tr('ui.foundation.mcp-tools-empty-match')}
              description={tr('ui.foundation.mcp-tools-empty-match-hint')}
            />
          ) : (
            <ul className={styles.list} data-testid="mcp-tools-list">
              {filtered.map((tool) => (
                <li key={tool.name} className={styles.item}>
                  <div className={styles.itemHead}>
                    <code className={styles.itemName}>
                      {tool.name.replace(`${server.id}__`, '')}
                    </code>
                    {tool.readOnly ? (
                      <Badge tone="success">{tr('ui.foundation.read-only')}</Badge>
                    ) : (
                      <Badge tone={tool.dangerous ? 'danger' : 'warning'}>
                        {tool.dangerous
                          ? tr('ui.foundation.destructive')
                          : tr('ui.foundation.mcp-write-badge')}
                      </Badge>
                    )}
                  </div>
                  {tool.description && <p className={styles.itemDesc}>{tr(tool.description)}</p>}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </Modal>
  );
};
