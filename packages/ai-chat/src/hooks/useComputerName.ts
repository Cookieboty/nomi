/**
 * 电脑名（侧栏底部的用户入口显示它，见 services/computerName）。
 * 首帧可能还是空串，取到后自动更新；取不到一直是空串，调用方回退到原来的文案。
 */
import { useEffect, useSyncExternalStore } from 'react';

import { getComputerName, loadComputerName, subscribeComputerName } from '../services/computerName';

export function useComputerName(): string {
  const name = useSyncExternalStore(subscribeComputerName, getComputerName, () => '');
  useEffect(() => {
    void loadComputerName();
  }, []);
  return name;
}
