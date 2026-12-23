import { useCallback, useEffect, useState, type RefObject } from 'react';

import {
  consumePendingDeliveryTarget,
  DELIVERY_TARGET_EVENT,
  type DeliveryTarget,
} from '../../services/deliveryTarget';

export function useDeliveryTarget(
  draftKey: string,
  enabled: boolean,
  textareaRef: RefObject<HTMLTextAreaElement | null>,
) {
  const [deliveryTarget, setDeliveryTarget] = useState<DeliveryTarget | null>(null);

  useEffect(() => {
    queueMicrotask(() => setDeliveryTarget(null));
  }, [draftKey]);

  useEffect(() => {
    if (!enabled) return;
    const pending = consumePendingDeliveryTarget();
    if (pending) {
      queueMicrotask(() => {
        setDeliveryTarget(pending);
        requestAnimationFrame(() => textareaRef.current?.focus());
      });
    }
    const onSelect = (e: Event) => {
      const detail = (e as CustomEvent<{ target?: DeliveryTarget }>).detail;
      const next = consumePendingDeliveryTarget() ?? detail?.target;
      if (next !== 'canvas' && next !== 'images') return;
      setDeliveryTarget(next);
      requestAnimationFrame(() => textareaRef.current?.focus());
    };
    window.addEventListener(DELIVERY_TARGET_EVENT, onSelect);
    return () => window.removeEventListener(DELIVERY_TARGET_EVENT, onSelect);
  }, [enabled, textareaRef]);

  const toggleDeliveryTarget = useCallback(
    (target: DeliveryTarget) => {
      setDeliveryTarget((cur) => (cur === target ? null : target));
      requestAnimationFrame(() => textareaRef.current?.focus());
    },
    [textareaRef],
  );

  const clearDeliveryTarget = useCallback(() => setDeliveryTarget(null), []);

  return { deliveryTarget, toggleDeliveryTarget, clearDeliveryTarget };
}
