import { cliName, isBuiltinCliId } from '@nomi-ai/cli-catalog';
import { brand } from '@nomi-ai/types';
import { BrandIcon, Button, Icon, t } from '@nomi-ai/ui';
import { IconServer as Server } from '@tabler/icons-react';
import React from 'react';

import type { DiscoveredProvider } from '../../services/gatewayClient';
import type { ProviderPreset } from '../../services/providerClient';

import styles from './index.module.css';

interface Props {
  items: DiscoveredProvider[];
  presetsById: ReadonlyMap<string, ProviderPreset>;
  busyId: string | null;
  onImport: (id: string) => void;
}

export const DiscoveredProvidersSection: React.FC<Props> = ({
  items,
  presetsById,
  busyId,
  onImport,
}) => {
  if (!items.length) return null;

  return (
    <section className={styles.sectionBlock} aria-labelledby="discovered-providers-heading">
      <div className={styles.sectionHeader}>
        <div className={styles.sectionHeadingGroup}>
          <h3 id="discovered-providers-heading" className={styles.sectionTitle}>
            {t('ui.models.discovered-title')}
          </h3>
        </div>
      </div>
      <p className={styles.sectionDesc}>{t('ui.models.discovered-desc', brand.appName)}</p>
      <div className={styles.providerGroupCard} data-testid="discovered-providers-section">
        {items.map((item) => {
          const preset = item.matchedPreset ? presetsById.get(item.matchedPreset) : undefined;
          const clientLabel = isBuiltinCliId(item.client) ? cliName(item.client) : item.client;
          const sourceText = t(
            'ui.models.discovered-source-detail',
            clientLabel,
            item.sourceFile,
            item.sourceDetail,
          );
          const recognizedText =
            item.matchedName || item.matchedPreset
              ? t('ui.models.discovered-recognized', item.matchedName ?? item.matchedPreset!)
              : '';
          const metaParts = [sourceText, recognizedText, item.keyMasked].filter(Boolean);

          return (
            <div
              key={item.id}
              className={styles.discoveredRow}
              data-testid={`discovered-${item.id}`}
            >
              <span className={styles.providerIconBox} aria-hidden>
                {item.matchedPreset ? (
                  <BrandIcon
                    brand={preset?.icon ?? item.matchedPreset}
                    name={item.displayName}
                    customSvg={preset?.iconSvg}
                    customMono={preset?.iconMono}
                    size={20}
                  />
                ) : (
                  <Icon icon={Server} size={18} />
                )}
              </span>
              <div className={styles.providerTextCol}>
                <div className={styles.providerTitleRow}>
                  <span className={styles.providerLabel}>{item.displayName}</span>
                </div>
                <div className={styles.providerSubRow}>{metaParts.join(' · ')}</div>
              </div>
              <Button
                size="sm"
                variant="secondary"
                disabled={busyId !== null}
                onClick={() => onImport(item.id)}
                data-testid={`discovered-import-${item.id}`}
              >
                {busyId === item.id
                  ? t('ui.models.discovered-importing')
                  : t('ui.foundation.import')}
              </Button>
            </div>
          );
        })}
      </div>
    </section>
  );
};
