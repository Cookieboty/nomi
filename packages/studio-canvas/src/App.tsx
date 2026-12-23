import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import type { CanvasHostBridge } from './bridge';
import { CanvasNode } from './components/CanvasNode';
import { CommentDrawer } from './components/CommentDrawer';
import { OutlineDrawer, type OutlineFilter } from './components/OutlineDrawer';
import { Toolbar } from './components/Toolbar';
import { exportCanvasToJson, exportCanvasToPngBase64, exportCanvasToSvg } from './exportSvg';
import { tr } from './locales';
import {
  CANVAS_PALETTE,
  parseShapePayload,
  type CanvasPaletteSwatch,
  type CanvasShapeKind,
  type CanvasTool,
  type StudioDocView,
  type StudioItem,
} from './types';

const MAX_ACTIVE_HTML_FRAMES = 10;
const CULL_PADDING = 240;

type DragAction =
  | { kind: 'pan'; startX: number; startY: number; originX: number; originY: number }
  | {
      kind: 'move';
      id: string;
      startX: number;
      startY: number;
      origX: number;
      origY: number;
      curX: number;
      curY: number;
    }
  | {
      kind: 'resize';
      id: string;
      startX: number;
      startY: number;
      origW: number;
      origH: number;
      curW: number;
      curH: number;
    }
  | { kind: 'freehand'; points: Array<[number, number]> };

export const App: React.FC<{ bridge: CanvasHostBridge }> = ({ bridge }) => {
  const [docId, setDocId] = useState(bridge.docId);
  const [locale, setLocale] = useState(bridge.locale);
  const [view, setView] = useState<StudioDocView | null>(null);
  const [error, setError] = useState<string | null>(null);

  const [activePageId, setActivePageId] = useState('');
  const [tool, setTool] = useState<CanvasTool>('select');
  const [swatch, setSwatch] = useState<CanvasPaletteSwatch>(CANVAS_PALETTE[0]!);
  const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set());
  const [connectFromId, setConnectFromId] = useState<string | null>(null);

  const [pan, setPan] = useState({ x: 40, y: 72 });
  const [zoom, setZoom] = useState(1);
  const [showGrid, setShowGrid] = useState(true);

  const [outlineOpen, setOutlineOpen] = useState(false);
  const [commentsOpen, setCommentsOpen] = useState(false);
  const [exportOpen, setExportOpen] = useState(false);
  const [outlineFilter, setOutlineFilter] = useState<OutlineFilter>('all');
  const [outlineSearch, setOutlineSearch] = useState('');

  const [liveFreehand, setLiveFreehand] = useState<Array<[number, number]> | null>(null);
  const [liveOverrides, setLiveOverrides] = useState<
    Record<string, { x?: number; y?: number; w?: number; h?: number }>
  >({});
  const [resolvedImages, setResolvedImages] = useState<Record<string, string>>({});

  const viewportRef = useRef<HTMLDivElement>(null);
  const dragRef = useRef<DragAction | null>(null);
  const spaceDownRef = useRef(false);
  const zoomRef = useRef(zoom);
  const pendingImageRefs = useRef<Set<string>>(new Set());

  useEffect(() => {
    zoomRef.current = zoom;
  }, [zoom]);

  const applyZoom = useCallback((next: number) => {
    const clamped = Math.min(3, Math.max(0.1, Number(next.toFixed(2))));
    zoomRef.current = clamped;
    setZoom(clamped);
    return clamped;
  }, []);

  const refreshDoc = useCallback(
    async (targetDocId: string) => {
      if (!targetDocId) return;
      try {
        const next = await bridge.getDoc(targetDocId);
        setView(next);
        setError(null);
        setActivePageId((prev) => {
          const pages = next.document.pages ?? [];
          if (prev && pages.some((p) => p.id === prev)) return prev;
          return pages[0]?.id ?? '';
        });
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
      }
    },
    [bridge],
  );

  useEffect(() => {
    void refreshDoc(docId);
    void bridge.loadViewport(docId).then((saved) => {
      if (!saved) return;
      if (typeof saved.x === 'number' && typeof saved.y === 'number') {
        setPan({ x: saved.x, y: saved.y });
      }
      if (typeof saved.zoom === 'number' && saved.zoom >= 0.1 && saved.zoom <= 3) {
        applyZoom(saved.zoom);
      }
      if (typeof saved.showGrid === 'boolean') setShowGrid(saved.showGrid);
      if (saved.pageId) setActivePageId(saved.pageId);
    });
  }, [applyZoom, bridge, docId, refreshDoc]);

  useEffect(() => {
    const offDoc = bridge.onDocChanged(() => void refreshDoc(docId));
    const offLocale = bridge.onLocaleChange(setLocale);
    const offCtx = bridge.onContextChange((nextId) => setDocId(nextId));
    return () => {
      offDoc();
      offLocale();
      offCtx();
    };
  }, [bridge, docId, refreshDoc]);

  useEffect(() => {
    if (!docId) return;
    const tid = window.setTimeout(() => {
      void bridge.saveViewport(docId, {
        x: pan.x,
        y: pan.y,
        zoom,
        pageId: activePageId || undefined,
        showGrid,
      });
    }, 350);
    return () => window.clearTimeout(tid);
  }, [bridge, docId, pan.x, pan.y, zoom, activePageId, showGrid]);

  const pages = useMemo(() => view?.document.pages ?? [], [view]);
  const effectivePageId = activePageId || pages[0]?.id || 'page_1';

  const pageItems = useMemo(() => {
    if (!view) return [];
    return Object.values(view.document.items ?? {})
      .filter((it) => !effectivePageId || it.pageId === effectivePageId)
      .map((it) => {
        const ov = liveOverrides[it.id];
        return ov ? { ...it, layout: { ...it.layout, ...ov } } : it;
      })
      .sort((a, b) => (a.layout?.order ?? 0) - (b.layout?.order ?? 0));
  }, [view, effectivePageId, liveOverrides]);

  const annotations = useMemo(() => view?.document.annotations ?? [], [view]);
  const openCommentCount = useMemo(
    () => annotations.filter((a) => a.status === 'open').length,
    [annotations],
  );

  const visibleItems = useMemo(() => {
    const box = viewportRef.current?.getBoundingClientRect();
    if (!box || box.width <= 0 || box.height <= 0) return pageItems;
    const minX = (-pan.x - CULL_PADDING) / zoom;
    const minY = (-pan.y - CULL_PADDING) / zoom;
    const maxX = (box.width - pan.x + CULL_PADDING) / zoom;
    const maxY = (box.height - pan.y + CULL_PADDING) / zoom;
    return pageItems.filter((it) => {
      const { x, y, w, h } = it.layout;
      return x + w >= minX && x <= maxX && y + h >= minY && y <= maxY;
    });
  }, [pageItems, pan.x, pan.y, zoom]);

  const allowedHtmlIds = useMemo(() => {
    const htmlIds = visibleItems.filter((it) => it.contentType === 'html').map((it) => it.id);
    const prioritized = [
      ...htmlIds.filter((id) => selectedIds.has(id)),
      ...htmlIds.filter((id) => !selectedIds.has(id)),
    ];
    return new Set(prioritized.slice(0, MAX_ACTIVE_HTML_FRAMES));
  }, [visibleItems, selectedIds]);

  useEffect(() => {
    if (!docId || !bridge.readAssetDataUrl) return;
    const readAsset = bridge.readAssetDataUrl;
    for (const it of visibleItems) {
      if (it.contentType !== 'image' && it.contentType !== 'svg') continue;
      const raw = (view?.payloads?.[it.id] ?? '').trim();
      if (
        !raw ||
        raw.startsWith('data:image/') ||
        (!raw.startsWith('studio-asset://') &&
          !raw.startsWith('chat-asset://images/') &&
          !raw.startsWith('assets/'))
      ) {
        continue;
      }
      const key = `${docId}\0${raw}`;
      if (resolvedImages[key] || pendingImageRefs.current.has(key)) continue;
      pendingImageRefs.current.add(key);
      void readAsset(docId, raw)
        .then((dataUrl) => {
          if (dataUrl) {
            setResolvedImages((prev) => (prev[key] ? prev : { ...prev, [key]: dataUrl }));
          }
        })
        .catch(() => undefined)
        .finally(() => {
          pendingImageRefs.current.delete(key);
        });
    }
  }, [docId, bridge, visibleItems, view?.payloads, resolvedImages]);

  const toWorld = useCallback(
    (clientX: number, clientY: number) => {
      const rect = viewportRef.current?.getBoundingClientRect();
      const left = rect?.left ?? 0;
      const top = rect?.top ?? 0;
      return {
        x: (clientX - left - pan.x) / zoom,
        y: (clientY - top - pan.y) / zoom,
      };
    },
    [pan.x, pan.y, zoom],
  );

  const createShapeAt = useCallback(
    async (kind: CanvasShapeKind, wx: number, wy: number) => {
      if (!docId) return;
      const w = kind === 'sticky' ? 220 : kind === 'text' ? 200 : 180;
      const h = kind === 'sticky' ? 160 : kind === 'text' ? 60 : 120;
      const defaultText =
        kind === 'sticky'
          ? tr(locale, 'node.defaultSticky')
          : kind === 'text'
            ? tr(locale, 'node.defaultText')
            : tr(locale, 'node.defaultShape');
      const payload = JSON.stringify({
        kind,
        text: defaultText,
        fill: swatch.fill,
        stroke: swatch.stroke,
        textColor: swatch.textColor,
        fontSize: 14,
      });
      const res = await bridge.upsertItems({
        docId,
        summary: `Add ${kind}`,
        items: [
          {
            pageId: effectivePageId,
            title: defaultText,
            contentType: 'custom-json',
            payload,
            layout: {
              x: Math.round(wx - w / 2),
              y: Math.round(wy - h / 2),
              w,
              h,
              order: pageItems.length,
              zIndex: pageItems.length + 1,
            },
            markBaseline: true,
          },
        ],
      });
      setView((prev) => (prev ? { ...prev, document: res.document } : prev));
      await refreshDoc(docId);
      if (res.updatedItemIds[0]) {
        setSelectedIds(new Set([res.updatedItemIds[0]]));
      }
      setTool('select');
    },
    [bridge, docId, effectivePageId, locale, pageItems.length, refreshDoc, swatch],
  );

  const handleSelectItem = useCallback(
    (id: string, additive: boolean) => {
      if (tool === 'connect') {
        if (!connectFromId) {
          setConnectFromId(id);
          return;
        }
        if (connectFromId !== id && view) {
          const nextEdges = [
            ...(view.document.edges ?? []),
            {
              id: `edge_${Date.now().toString(36)}`,
              fromItemId: connectFromId,
              toItemId: id,
              kind: 'flow',
            },
          ];
          void bridge.upsertEdges(docId, nextEdges, true).then(() => refreshDoc(docId));
        }
        setConnectFromId(null);
        setTool('select');
        return;
      }

      setSelectedIds((prev) => {
        if (!additive) return new Set([id]);
        const next = new Set(prev);
        if (next.has(id)) next.delete(id);
        else next.add(id);
        return next;
      });
    },
    [bridge, connectFromId, docId, refreshDoc, tool, view],
  );

  const handleDeleteSelected = useCallback(async () => {
    if (selectedIds.size === 0 || !docId) return;
    const ids = [...selectedIds];
    const ok = await bridge.confirm(tr(locale, 'confirm.delete', ids.length), { danger: true });
    if (!ok) return;
    await bridge.patchItems({ docId, summary: 'Delete items', deleteItemIds: ids });
    setSelectedIds(new Set());
    await refreshDoc(docId);
  }, [bridge, docId, locale, refreshDoc, selectedIds]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing) return;
      const target = e.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)
      ) {
        return;
      }
      if (e.code === 'Space' && !e.metaKey && !e.ctrlKey && !e.altKey) {
        spaceDownRef.current = true;
      }
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      const k = e.key.toLowerCase();
      if (k === 'escape') {
        setConnectFromId(null);
        setTool('select');
        setExportOpen(false);
      } else if (k === 'v') setTool('select');
      else if (k === 'h') setTool('pan');
      else if (k === 'n') setTool('sticky');
      else if (k === 'r') setTool('rect');
      else if (k === 'o') setTool('ellipse');
      else if (k === 't') setTool('text');
      else if (k === 'p') setTool('freehand');
      else if (k === 'l') setTool('connect');
      else if (k === 'c') setTool('comment');
      else if (k === 'delete' || k === 'backspace') void handleDeleteSelected();
    };
    const onKeyUp = (e: KeyboardEvent) => {
      if (e.code === 'Space') spaceDownRef.current = false;
    };
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('keyup', onKeyUp);
    return () => {
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('keyup', onKeyUp);
    };
  }, [handleDeleteSelected]);

  const handleViewportPointerDown = (e: React.PointerEvent) => {
    setExportOpen(false);
    const isPanning = tool === 'pan' || e.button === 1 || spaceDownRef.current;
    if (isPanning) {
      e.currentTarget.setPointerCapture?.(e.pointerId);
      dragRef.current = {
        kind: 'pan',
        startX: e.clientX,
        startY: e.clientY,
        originX: pan.x,
        originY: pan.y,
      };
      return;
    }

    if (e.button !== 0) return;
    const pt = toWorld(e.clientX, e.clientY);

    if (tool === 'freehand') {
      e.currentTarget.setPointerCapture?.(e.pointerId);
      dragRef.current = { kind: 'freehand', points: [[pt.x, pt.y]] };
      setLiveFreehand([[pt.x, pt.y]]);
      return;
    }

    if (
      tool === 'sticky' ||
      tool === 'rect' ||
      tool === 'ellipse' ||
      tool === 'diamond' ||
      tool === 'text'
    ) {
      void createShapeAt(tool, pt.x, pt.y);
      return;
    }

    if (
      e.target === e.currentTarget ||
      (e.target as HTMLElement).classList.contains('canvas-world')
    ) {
      setSelectedIds(new Set());
    }
  };

  const handleViewportPointerMove = (e: React.PointerEvent) => {
    const act = dragRef.current;
    if (!act) return;
    if (act.kind === 'pan') {
      setPan({
        x: act.originX + (e.clientX - act.startX),
        y: act.originY + (e.clientY - act.startY),
      });
      return;
    }
    if (act.kind === 'move') {
      const dx = (e.clientX - act.startX) / zoom;
      const dy = (e.clientY - act.startY) / zoom;
      act.curX = Math.round(act.origX + dx);
      act.curY = Math.round(act.origY + dy);
      setLiveOverrides((prev) => ({
        ...prev,
        [act.id]: { ...prev[act.id], x: act.curX, y: act.curY },
      }));
      return;
    }
    if (act.kind === 'resize') {
      const dx = (e.clientX - act.startX) / zoom;
      const dy = (e.clientY - act.startY) / zoom;
      act.curW = Math.max(80, Math.round(act.origW + dx));
      act.curH = Math.max(48, Math.round(act.origH + dy));
      setLiveOverrides((prev) => ({
        ...prev,
        [act.id]: { ...prev[act.id], w: act.curW, h: act.curH },
      }));
      return;
    }
    if (act.kind === 'freehand') {
      const pt = toWorld(e.clientX, e.clientY);
      act.points.push([pt.x, pt.y]);
      setLiveFreehand([...act.points]);
    }
  };

  const handleViewportPointerUp = async () => {
    const act = dragRef.current;
    dragRef.current = null;
    if (!act || !docId) return;

    if (act.kind === 'move' && (act.curX !== act.origX || act.curY !== act.origY)) {
      const target = view?.document.items[act.id];
      if (target) {
        await bridge.patchItems({
          docId,
          summary: 'Move item',
          patches: [{ id: act.id, layout: { ...target.layout, x: act.curX, y: act.curY } }],
        });
        await refreshDoc(docId);
      }
      setLiveOverrides({});
    } else if (act.kind === 'resize' && (act.curW !== act.origW || act.curH !== act.origH)) {
      const target = view?.document.items[act.id];
      if (target) {
        await bridge.patchItems({
          docId,
          summary: 'Resize item',
          patches: [{ id: act.id, layout: { ...target.layout, w: act.curW, h: act.curH } }],
        });
        await refreshDoc(docId);
      }
      setLiveOverrides({});
    } else if (act.kind === 'freehand') {
      setLiveFreehand(null);
      if (act.points.length >= 2) {
        let minX = Infinity;
        let minY = Infinity;
        let maxX = -Infinity;
        let maxY = -Infinity;
        for (const [px, py] of act.points) {
          if (px < minX) minX = px;
          if (py < minY) minY = py;
          if (px > maxX) maxX = px;
          if (py > maxY) maxY = py;
        }
        const rel = act.points.map<[number, number]>(([px, py]) => [
          Math.round(px - minX),
          Math.round(py - minY),
        ]);
        await bridge.upsertItems({
          docId,
          summary: 'Freehand stroke',
          items: [
            {
              pageId: effectivePageId,
              title: 'Sketch',
              contentType: 'custom-json',
              payload: JSON.stringify({
                kind: 'freehand',
                fill: 'transparent',
                stroke: swatch.stroke,
                textColor: swatch.textColor,
                points: rel,
              }),
              layout: {
                x: Math.round(minX),
                y: Math.round(minY),
                w: Math.max(24, Math.round(maxX - minX)),
                h: Math.max(24, Math.round(maxY - minY)),
                order: pageItems.length,
                zIndex: pageItems.length + 1,
              },
              markBaseline: true,
            },
          ],
        });
        await refreshDoc(docId);
      }
    }
  };

  const handleWheel = (e: React.WheelEvent) => {
    if (!e.ctrlKey && !e.metaKey) {
      setPan((p) => ({ x: p.x - e.deltaX, y: p.y - e.deltaY }));
      return;
    }
    e.preventDefault();
    const prevZoom = zoomRef.current;
    const factor = e.deltaY > 0 ? 0.9 : 1.1;
    const nextZoom = applyZoom(prevZoom * factor);
    const rect = viewportRef.current?.getBoundingClientRect();
    const cx = e.clientX - (rect?.left ?? 0);
    const cy = e.clientY - (rect?.top ?? 0);
    const ratio = nextZoom / prevZoom;
    setPan((p) => ({
      x: cx - (cx - p.x) * ratio,
      y: cy - (cy - p.y) * ratio,
    }));
  };

  const handleFitView = () => {
    const box = viewportRef.current?.getBoundingClientRect();
    if (!box || pageItems.length === 0) {
      setPan({ x: 40, y: 72 });
      applyZoom(1);
      return;
    }
    let minX = Infinity;
    let minY = Infinity;
    let maxX = -Infinity;
    let maxY = -Infinity;
    for (const it of pageItems) {
      minX = Math.min(minX, it.layout.x);
      minY = Math.min(minY, it.layout.y);
      maxX = Math.max(maxX, it.layout.x + it.layout.w);
      maxY = Math.max(maxY, it.layout.h + it.layout.y);
    }
    const bw = Math.max(1, maxX - minX);
    const bh = Math.max(1, maxY - minY);
    const nextZoom = Math.min(
      1.5,
      Math.max(0.15, Math.min((box.width - 120) / bw, (box.height - 140) / bh)),
    );
    const clampedZoom = applyZoom(nextZoom);
    setPan({
      x: Math.round((box.width - bw * clampedZoom) / 2 - minX * clampedZoom),
      y: Math.round((box.height - bh * clampedZoom) / 2 - minY * clampedZoom),
    });
  };

  const handleCommitText = async (id: string, nextText: string) => {
    const item = view?.document.items[id];
    const shape = item ? parseShapePayload(item, view?.payloads?.[id]) : null;
    if (!item || !shape || !docId) return;
    await bridge.upsertItems({
      docId,
      summary: 'Edit text',
      items: [
        {
          id,
          pageId: item.pageId,
          title: nextText.slice(0, 40) || item.title,
          contentType: 'custom-json',
          payload: JSON.stringify({ ...shape, text: nextText }),
          layout: item.layout,
          markBaseline: true,
        },
      ],
    });
    await refreshDoc(docId);
  };

  const handleSelectSwatch = async (nextSwatch: CanvasPaletteSwatch) => {
    setSwatch(nextSwatch);
    if (selectedIds.size === 0 || !view || !docId) return;
    const updates = [...selectedIds]
      .map((id) => {
        const it = view.document.items[id];
        const shape = it ? parseShapePayload(it, view.payloads?.[id]) : null;
        if (!it || !shape) return null;
        return {
          id,
          pageId: it.pageId,
          title: it.title,
          contentType: 'custom-json',
          payload: JSON.stringify({
            ...shape,
            fill: nextSwatch.fill,
            stroke: nextSwatch.stroke,
            textColor: nextSwatch.textColor,
          }),
          layout: it.layout,
          markBaseline: true,
        };
      })
      .filter((x): x is NonNullable<typeof x> => x !== null);
    if (updates.length > 0) {
      await bridge.upsertItems({ docId, summary: 'Recolor items', items: updates });
      await refreshDoc(docId);
    }
  };

  const handleAttachSelected = async () => {
    if (!view || selectedIds.size === 0) return;
    const picked = pageItems.filter((it) => selectedIds.has(it.id));
    await bridge.attachContext({
      docId,
      title: view.document.title,
      items: picked.map((it) => ({ id: it.id, title: it.title })),
      comments: annotations
        .filter((a) => a.status === 'open' && selectedIds.has(a.itemId))
        .map((a) => ({ itemId: a.itemId, body: a.body, author: a.author })),
    });
  };

  const handleAskAiByComments = async () => {
    if (!view) return;
    const open = annotations.filter((a) => a.status === 'open');
    if (open.length === 0) return;
    const itemSet = new Set(open.map((a) => a.itemId));
    const related = pageItems.filter((it) => itemSet.has(it.id));
    await bridge.sendPrompt({
      docId,
      title: view.document.title,
      items: related.map((it) => ({ id: it.id, title: it.title })),
      comments: open.map((a) => ({ itemId: a.itemId, body: a.body, author: a.author })),
      prompt: tr(locale, 'comments.aiPromptHeader'),
    });
  };

  const handleExport = async (fmt: 'svg' | 'png' | 'json') => {
    setExportOpen(false);
    if (!view) return;
    const slug = (view.document.title || 'canvas').replace(/[^a-zA-Z0-9._-]+/g, '-');
    if (fmt === 'svg') {
      await bridge.exportFile({
        defaultName: `${slug}.svg`,
        filterName: 'SVG',
        contentText: exportCanvasToSvg(view, effectivePageId),
      });
    } else if (fmt === 'png') {
      const b64 = await exportCanvasToPngBase64(view, effectivePageId);
      await bridge.exportFile({
        defaultName: `${slug}.png`,
        filterName: 'PNG',
        contentBase64: b64,
      });
    } else {
      await bridge.exportFile({
        defaultName: `${slug}.json`,
        filterName: 'JSON',
        contentText: exportCanvasToJson(view),
      });
    }
  };

  const pageById = useMemo(() => new Map(pageItems.map((it) => [it.id, it])), [pageItems]);
  const selectedFirstId = selectedIds.size === 1 ? [...selectedIds][0]! : null;

  return (
    <div className="canvas-app" data-testid="studio-canvas-app">
      <Toolbar
        locale={locale}
        tool={tool}
        swatch={swatch}
        selectedCount={selectedIds.size}
        openCommentCount={openCommentCount}
        outlineOpen={outlineOpen}
        commentsOpen={commentsOpen}
        onSelectTool={(t) => {
          setConnectFromId(null);
          setTool(t);
        }}
        onSelectSwatch={(sw) => void handleSelectSwatch(sw)}
        onToggleOutline={() => setOutlineOpen((v) => !v)}
        onToggleComments={() => setCommentsOpen((v) => !v)}
        onArrange={() =>
          void bridge.arrangeLayout(docId, effectivePageId).then(() => refreshDoc(docId))
        }
        onAttachToChat={() => void handleAttachSelected()}
        onAskAiComments={() => void handleAskAiByComments()}
        onDeleteSelected={() => void handleDeleteSelected()}
        onToggleExportMenu={() => setExportOpen((v) => !v)}
      />

      {exportOpen && (
        <div className="export-menu" role="menu" data-testid="export-menu">
          <button
            type="button"
            className="tb-btn"
            data-testid="export-svg"
            onClick={() => void handleExport('svg')}
          >
            {tr(locale, 'action.exportSvg')}
          </button>
          <button
            type="button"
            className="tb-btn"
            data-testid="export-png"
            onClick={() => void handleExport('png')}
          >
            {tr(locale, 'action.exportPng')}
          </button>
          <button
            type="button"
            className="tb-btn"
            data-testid="export-json"
            onClick={() => void handleExport('json')}
          >
            {tr(locale, 'action.exportJson')}
          </button>
        </div>
      )}

      {outlineOpen && (
        <OutlineDrawer
          locale={locale}
          pages={pages}
          activePageId={effectivePageId}
          items={pageItems}
          annotations={annotations}
          selectedIds={selectedIds}
          filter={outlineFilter}
          search={outlineSearch}
          onFilterChange={setOutlineFilter}
          onSearchChange={setOutlineSearch}
          onSelectPage={setActivePageId}
          onNewPage={() => {
            void bridge
              .prompt(tr(locale, 'outline.pagePrompt'), {
                defaultValue: tr(locale, 'outline.defaultPage'),
              })
              .then(async (title) => {
                const name = title?.trim();
                if (!name) return;
                const nextPage = {
                  id: `page_${Date.now().toString(36)}`,
                  title: name,
                  order: pages.length,
                };
                await bridge.updatePages(docId, [...pages, nextPage]);
                await refreshDoc(docId);
                setActivePageId(nextPage.id);
              });
          }}
          onFocusItem={(it: StudioItem) => {
            setSelectedIds(new Set([it.id]));
            const box = viewportRef.current?.getBoundingClientRect();
            const vw = box?.width ?? 800;
            const vh = box?.height ?? 600;
            setPan({
              x: Math.round(vw / 2 - (it.layout.x + it.layout.w / 2) * zoom),
              y: Math.round(vh / 2 - (it.layout.y + it.layout.h / 2) * zoom),
            });
          }}
          onAcceptAllChanged={() => void bridge.acceptRevision(docId).then(() => refreshDoc(docId))}
        />
      )}

      {commentsOpen && (
        <CommentDrawer
          locale={locale}
          items={pageItems}
          selectedItemId={selectedFirstId}
          annotations={annotations}
          onAddComment={(itemId, body) =>
            void bridge.addComment({ docId, itemId, body }).then(() => refreshDoc(docId))
          }
          onReplyComment={(annId, body) =>
            void bridge.replyComment(docId, annId, body).then(() => refreshDoc(docId))
          }
          onResolveComment={(annId) =>
            void bridge.resolveComment(docId, annId).then(() => refreshDoc(docId))
          }
          onClose={() => setCommentsOpen(false)}
        />
      )}

      <div
        ref={viewportRef}
        data-testid="canvas-viewport"
        className={`canvas-viewport ${showGrid ? 'canvas-viewport--grid' : ''}`}
        style={
          showGrid
            ? {
                backgroundPosition: `${pan.x}px ${pan.y}px`,
                backgroundSize: `${24 * zoom}px ${24 * zoom}px`,
                cursor: tool === 'pan' ? 'grab' : tool === 'freehand' ? 'crosshair' : 'default',
              }
            : { cursor: tool === 'pan' ? 'grab' : tool === 'freehand' ? 'crosshair' : 'default' }
        }
        onPointerDown={handleViewportPointerDown}
        onPointerMove={handleViewportPointerMove}
        onPointerUp={() => void handleViewportPointerUp()}
        onWheel={handleWheel}
      >
        <div
          className="canvas-world"
          style={{ transform: `translate(${pan.x}px, ${pan.y}px) scale(${zoom})` }}
        >
          <svg className="canvas-edges" width="1" height="1">
            {(view?.document.edges ?? []).map((edge) => {
              const from = pageById.get(edge.fromItemId);
              const to = pageById.get(edge.toItemId);
              if (!from || !to) return null;
              const x1 = from.layout.x + from.layout.w / 2;
              const y1 = from.layout.y + from.layout.h / 2;
              const x2 = to.layout.x + to.layout.w / 2;
              const y2 = to.layout.y + to.layout.h / 2;
              return (
                <line
                  key={edge.id}
                  x1={x1}
                  y1={y1}
                  x2={x2}
                  y2={y2}
                  stroke="#64748b"
                  strokeWidth={2}
                />
              );
            })}
            {liveFreehand && liveFreehand.length > 1 && (
              <path
                d={liveFreehand.map(([px, py], i) => `${i === 0 ? 'M' : 'L'}${px},${py}`).join(' ')}
                fill="none"
                stroke={swatch.stroke}
                strokeWidth={3}
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            )}
          </svg>

          {visibleItems.map((it) => {
            const rawPayload = (view?.payloads?.[it.id] ?? '').trim();
            const resolvedImageSrc =
              docId && rawPayload ? resolvedImages[`${docId}\0${rawPayload}`] : undefined;
            return (
              <CanvasNode
                key={it.id}
                item={it}
                payload={view?.payloads?.[it.id]}
                resolvedImageSrc={resolvedImageSrc}
                annotations={annotations.filter((a) => a.itemId === it.id)}
                locale={locale}
                selected={selectedIds.has(it.id)}
                connectSource={connectFromId === it.id}
                zoom={zoom}
                allowIframe={allowedHtmlIds.has(it.id)}
                commentMode={tool === 'comment'}
                onSelect={handleSelectItem}
                onStartDrag={(id, e) => {
                  const target = pageById.get(id);
                  if (!target) return;
                  dragRef.current = {
                    kind: 'move',
                    id,
                    startX: e.clientX,
                    startY: e.clientY,
                    origX: target.layout.x,
                    origY: target.layout.y,
                    curX: target.layout.x,
                    curY: target.layout.y,
                  };
                }}
                onStartResize={(id, e) => {
                  const target = pageById.get(id);
                  if (!target) return;
                  dragRef.current = {
                    kind: 'resize',
                    id,
                    startX: e.clientX,
                    startY: e.clientY,
                    origW: target.layout.w,
                    origH: target.layout.h,
                    curW: target.layout.w,
                    curH: target.layout.h,
                  };
                }}
                onCommitText={(id, txt) => void handleCommitText(id, txt)}
                onAddPinComment={(itemId, xPct, yPct) => {
                  void bridge.prompt(tr(locale, 'comments.promptAdd')).then(async (body) => {
                    const clean = body?.trim();
                    if (!clean) return;
                    await bridge.addComment({
                      docId,
                      itemId,
                      body: clean,
                      anchor: { xPct, yPct },
                    });
                    setTool('select');
                    setCommentsOpen(true);
                    await refreshDoc(docId);
                  });
                }}
                onClickPin={(itemId) => {
                  setSelectedIds(new Set([itemId]));
                  setCommentsOpen(true);
                }}
              />
            );
          })}
        </div>

        {error && (
          <div className="empty-hint" data-testid="canvas-error">
            {tr(locale, 'error.loadFailed', error)}
          </div>
        )}
        {!error && view && pageItems.length === 0 && (
          <div className="empty-hint" data-testid="canvas-empty-hint">
            {tool === 'connect'
              ? tr(locale, 'status.connecting')
              : tr(locale, 'status.emptyCanvas')}
          </div>
        )}
      </div>

      <div className="bottom-bar">
        <span>{tr(locale, 'status.items', pageItems.length)}</span>
        <button type="button" className="tb-btn" onClick={handleFitView} data-testid="btn-fit-view">
          {tr(locale, 'action.fit')}
        </button>
        <button
          type="button"
          className="tb-btn"
          aria-label={tr(locale, 'action.zoomOut')}
          onClick={() => applyZoom(zoomRef.current * 0.8)}
          data-testid="btn-zoom-out"
        >
          -
        </button>
        <button
          type="button"
          className="tb-btn"
          onClick={() => applyZoom(1)}
          data-testid="btn-reset-zoom"
        >
          {Math.round(zoom * 100)}%
        </button>
        <button
          type="button"
          className="tb-btn"
          aria-label={tr(locale, 'action.zoomIn')}
          onClick={() => applyZoom(zoomRef.current * 1.25)}
          data-testid="btn-zoom-in"
        >
          +
        </button>
        <button
          type="button"
          className="tb-btn"
          aria-pressed={showGrid}
          onClick={() => setShowGrid((v) => !v)}
        >
          {tr(locale, 'action.grid')}
        </button>
      </div>
    </div>
  );
};
