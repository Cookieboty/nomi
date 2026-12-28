import React from 'react';

import type { WorkbenchState } from '../../../services/workbench';
import { PluginMarketplaceTab } from '../../ExtensionsPanel/PluginMarketplaceTab';

import type { MarketplaceKindFilter } from './WorkbenchMarketplaceGroup';

interface Props {
  wb?: WorkbenchState;
  initialMarketKind?: MarketplaceKindFilter;
}

/** 兼容入口：工作台插件已并入统一的「插件市场」（PluginMarketplaceTab）。 */
export const PluginsTab: React.FC<Props> = ({ initialMarketKind = 'all' }) => (
  <PluginMarketplaceTab initialKind={initialMarketKind} />
);
