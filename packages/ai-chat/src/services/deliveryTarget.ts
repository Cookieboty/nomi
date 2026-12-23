export type DeliveryTarget = 'canvas' | 'images';

export const DELIVERY_TARGET_EVENT = 'nomi:delivery-target';

const DELIVERY_TARGET_PATTERNS: Record<DeliveryTarget, string> = {
  canvas:
    '[Nomi delivery target: canvas — Deliver the result as multi-artboard visual drafts in a Spatial Canvas (ui-canvas) via studio_create_doc / studio_upsert_items / studio_arrange_layout (or use artifact_import_images with addToCanvas=true for generated raster images) so it appears directly in the Artifact Library. Never write directly into application data directories or control the Nomi window via Computer Use.]',
  images:
    '[Nomi delivery target: images — Generate the requested page images/screenshots in the workspace and batch-import them into the Artifact Library via artifact_import_images (set addToCanvas=true and provide clear titles/tags) so they appear immediately in both Images and Spatial Canvas. Never write directly into application data directories or control the Nomi window via Computer Use.]',
};

const DELIVERY_TARGET_RE = /\n*\[Nomi delivery target: (canvas|images) — [^\]]*\]/g;

export function appendDeliveryTargetInstruction(
  text: string,
  target: DeliveryTarget | null | undefined,
): string {
  if (!target) return text;
  const clean = stripDeliveryTargetInstruction(text).text.trim();
  const marker = DELIVERY_TARGET_PATTERNS[target];
  return clean ? `${clean}\n\n${marker}` : marker;
}

export function stripDeliveryTargetInstruction(raw: string): {
  text: string;
  target: DeliveryTarget | null;
} {
  let target: DeliveryTarget | null = null;
  const text = raw.replace(DELIVERY_TARGET_RE, (_m, kind: string) => {
    if (kind === 'canvas' || kind === 'images') {
      target = kind;
    }
    return '';
  });
  return { text: text.trimEnd(), target };
}

export function deliveryTargetLabelKey(target: DeliveryTarget): string {
  return target === 'canvas' ? 'ui.media.deliver-to-canvas' : 'ui.media.deliver-images-to-vault';
}

let pendingDeliveryTarget: DeliveryTarget | null = null;

export function consumePendingDeliveryTarget(): DeliveryTarget | null {
  const next = pendingDeliveryTarget;
  pendingDeliveryTarget = null;
  return next;
}

export function requestDeliveryTargetCompose(target: DeliveryTarget, prompt?: string): void {
  pendingDeliveryTarget = target;
  if (typeof window === 'undefined') return;
  window.dispatchEvent(
    new CustomEvent<{ target: DeliveryTarget; prompt?: string }>(DELIVERY_TARGET_EVENT, {
      detail: { target, prompt },
    }),
  );
}
