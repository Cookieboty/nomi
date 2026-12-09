import type React from 'react';

import type { BootScreenState } from '../BootScreen';

/**
 * 2.5.21 起不再绘制开屏动画。此组件保留挂载点，真实门闩在 state.ts + StartupReady。
 */
export const StartupBrandIntro: React.FC<{ bootState?: BootScreenState }> = () => null;
