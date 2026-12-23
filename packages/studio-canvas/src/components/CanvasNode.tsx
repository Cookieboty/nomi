import React, { useState } from 'react';

import { tr } from '../locales';
import { parseShapePayload, type StudioAnnotation, type StudioItem } from '../types';

export const CanvasNode: React.FC<{
  item: StudioItem;
  payload: string | undefined;
  resolvedImageSrc?: string;
  annotations: StudioAnnotation[];
  locale: string;
  selected: boolean;
  connectSource: boolean;
  zoom: number;
  allowIframe: boolean;
  onSelect: (id: string, additive: boolean) => void;
  onStartDrag: (id: string, e: React.PointerEvent) => void;
  onStartResize: (id: string, e: React.PointerEvent) => void;
  onCommitText: (id: string, nextText: string) => void;
  onAddPinComment: (itemId: string, xPct: number, yPct: number) => void;
  onClickPin: (itemId: string) => void;
  commentMode: boolean;
}> = ({
  item,
  payload,
  resolvedImageSrc,
  annotations,
  locale,
  selected,
  connectSource,
  zoom,
  allowIframe,
  onSelect,
  onStartDrag,
  onStartResize,
  onCommitText,
  onAddPinComment,
  onClickPin,
  commentMode,
}) => {
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState('');
  const shape = parseShapePayload(item, payload);
  const openPins = annotations.filter((a) => a.status === 'open');

  const handlePointerDown = (e: React.PointerEvent) => {
    if (e.button !== 0) return;
    if (commentMode) {
      e.stopPropagation();
      const box = e.currentTarget.getBoundingClientRect();
      const xPct =
        box.width > 0 ? Math.max(0, Math.min(1, (e.clientX - box.left) / box.width)) : 0.5;
      const yPct =
        box.height > 0 ? Math.max(0, Math.min(1, (e.clientY - box.top) / box.height)) : 0.5;
      onAddPinComment(item.id, xPct, yPct);
      return;
    }
    if (editing) return;
    onSelect(item.id, e.shiftKey || e.metaKey || e.ctrlKey);
    onStartDrag(item.id, e);
  };

  const renderShape = () => {
    if (!shape) return null;
    if (shape.kind === 'freehand' && shape.points && shape.points.length > 1) {
      const d = shape.points
        .map(([px, py], idx) => `${idx === 0 ? 'M' : 'L'}${px},${py}`)
        .join(' ');
      return (
        <svg
          width="100%"
          height="100%"
          viewBox={`0 0 ${Math.max(1, item.layout.w)} ${Math.max(1, item.layout.h)}`}
          style={{ overflow: 'visible' }}
        >
          <path
            d={d}
            fill="none"
            stroke={shape.stroke}
            strokeWidth={3}
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      );
    }

    if (shape.kind === 'diamond') {
      return (
        <div
          className="node-shape"
          onDoubleClick={() => {
            setDraft(shape.text ?? '');
            setEditing(true);
          }}
        >
          <svg
            width="100%"
            height="100%"
            viewBox="0 0 100 100"
            preserveAspectRatio="none"
            style={{ position: 'absolute', inset: 0 }}
          >
            <polygon
              points="50,2 98,50 50,98 2,50"
              fill={shape.fill}
              stroke={shape.stroke}
              strokeWidth="2.5"
            />
          </svg>
          <div
            style={{ position: 'relative', zIndex: 1, color: shape.textColor, textAlign: 'center' }}
          >
            {editing ? (
              <textarea
                className="textarea"
                autoFocus
                value={draft}
                onChange={(e) => setDraft(e.target.value)}
                onBlur={() => {
                  setEditing(false);
                  onCommitText(item.id, draft);
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Escape') setEditing(false);
                }}
              />
            ) : (
              shape.text || tr(locale, 'node.defaultShape')
            )}
          </div>
        </div>
      );
    }

    const kindClass =
      shape.kind === 'sticky'
        ? 'node-shape--sticky'
        : shape.kind === 'ellipse'
          ? 'node-shape--ellipse'
          : shape.kind === 'text'
            ? 'node-shape--text'
            : 'node-shape--rect';

    return (
      <div
        className={`node-shape ${kindClass}`}
        style={{
          background: shape.kind === 'text' ? 'transparent' : shape.fill,
          border: shape.kind === 'text' ? 'none' : `2px solid ${shape.stroke}`,
          color: shape.textColor,
          fontSize: shape.fontSize ?? 14,
        }}
        onDoubleClick={() => {
          setDraft(shape.text ?? '');
          setEditing(true);
        }}
      >
        {editing ? (
          <textarea
            className="textarea"
            autoFocus
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onBlur={() => {
              setEditing(false);
              onCommitText(item.id, draft);
            }}
            onKeyDown={(e) => {
              if (e.key === 'Escape') setEditing(false);
            }}
          />
        ) : (
          <span>
            {shape.text ||
              (shape.kind === 'sticky'
                ? tr(locale, 'node.defaultSticky')
                : shape.kind === 'text'
                  ? tr(locale, 'node.defaultText')
                  : tr(locale, 'node.defaultShape'))}
          </span>
        )}
      </div>
    );
  };

  const renderFrame = () => {
    const lowZoom = zoom < 0.35;
    const isHtml = item.contentType === 'html';
    const isImage = item.contentType === 'image';
    const isSvg = item.contentType === 'svg';
    const trimmed = (payload ?? '').trim();
    const imgSrc = isImage
      ? trimmed.startsWith('data:image/')
        ? trimmed
        : resolvedImageSrc
      : isSvg
        ? trimmed.startsWith('<svg') || trimmed.startsWith('<?xml')
          ? `data:image/svg+xml;charset=utf-8,${encodeURIComponent(trimmed)}`
          : trimmed.startsWith('data:image/')
            ? trimmed
            : resolvedImageSrc
        : undefined;
    return (
      <div className="node-frame" data-testid={`canvas-frame-${item.id}`}>
        <div className="node-frame-head">
          <span>{item.title || tr(locale, 'node.untitled')}</span>
          <span style={{ opacity: 0.65, fontWeight: 400 }}>{item.contentType}</span>
        </div>
        <div className="node-frame-body">
          {isHtml && allowIframe && !lowZoom ? (
            <iframe
              className="node-frame-iframe"
              sandbox=""
              title={item.title || item.id}
              srcDoc={payload ?? ''}
            />
          ) : isHtml ? (
            <div
              data-testid={`canvas-frame-lod-${item.id}`}
              style={{
                height: '100%',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                padding: 12,
                fontSize: 12,
                opacity: 0.7,
                textAlign: 'center',
              }}
            >
              {tr(locale, 'node.lodPreview')}
            </div>
          ) : (isImage || isSvg) && imgSrc ? (
            <img
              className="node-frame-image"
              data-testid={`canvas-frame-img-${item.id}`}
              src={imgSrc}
              alt={item.title || item.id}
              draggable={false}
            />
          ) : isImage || isSvg ? (
            <div
              data-testid={`canvas-frame-img-loading-${item.id}`}
              style={{
                height: '100%',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                padding: 12,
                fontSize: 12,
                opacity: 0.7,
                textAlign: 'center',
              }}
            >
              {item.title || item.id}
            </div>
          ) : (
            <pre className="node-frame-pre">{payload ?? ''}</pre>
          )}
        </div>
      </div>
    );
  };

  return (
    <div
      data-testid={`canvas-node-${item.id}`}
      className={`node-box ${selected ? 'node-box--selected' : ''} ${
        connectSource ? 'node-box--connect-source' : ''
      }`}
      style={{
        left: item.layout.x,
        top: item.layout.y,
        width: item.layout.w,
        height: item.layout.h,
        zIndex: item.layout.zIndex || 1,
      }}
      onPointerDown={handlePointerDown}
    >
      {shape ? renderShape() : renderFrame()}
      {item.changed && <span className="node-changed-dot">{tr(locale, 'node.changed')}</span>}
      {openPins.map((pin, idx) => (
        <button
          key={pin.id}
          type="button"
          className="node-pin"
          aria-label={pin.body}
          style={{
            left: `${Math.round((pin.anchor?.xPct ?? 0.85) * 100)}%`,
            top: `${Math.round((pin.anchor?.yPct ?? 0.15) * 100)}%`,
          }}
          onPointerDown={(e) => {
            e.stopPropagation();
            onClickPin(item.id);
          }}
        >
          {idx + 1}
        </button>
      ))}
      {selected && (
        <div
          className="node-resize-handle"
          data-testid={`canvas-resize-${item.id}`}
          onPointerDown={(e) => {
            e.stopPropagation();
            onStartResize(item.id, e);
          }}
        />
      )}
    </div>
  );
};
