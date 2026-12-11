import { FloatingTip } from '@nomi-ai/ui';
import React, { useId, useState } from 'react';

export interface SwarmHoverTipProps {
  content: React.ReactNode;
  placement?: 'bottom' | 'side';
  children: React.ReactElement;
}

type ChildEventProps = {
  'aria-describedby'?: string;
  onMouseEnter?: React.MouseEventHandler<HTMLElement>;
  onMouseLeave?: React.MouseEventHandler<HTMLElement>;
  onFocus?: React.FocusEventHandler<HTMLElement>;
  onBlur?: React.FocusEventHandler<HTMLElement>;
  onMouseDown?: React.MouseEventHandler<HTMLElement>;
};

/**
 * 基于 FloatingTip（Portal 到 body、fixed 定位）的轻量悬停/聚焦提示，
 * 避免在 overflow: hidden/auto 的蜂群条或抽屉顶栏中被父容器裁切遮挡。
 */
export const SwarmHoverTip: React.FC<SwarmHoverTipProps> = ({
  content,
  placement = 'bottom',
  children,
}) => {
  const tipId = useId();
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const child = children as React.ReactElement<ChildEventProps>;
  const orig = child.props;

  const describedBy =
    anchor && content
      ? [orig['aria-describedby'], tipId].filter(Boolean).join(' ')
      : orig['aria-describedby'];

  const cloned = React.cloneElement(child, {
    ...(describedBy ? { 'aria-describedby': describedBy } : {}),
    onMouseEnter: (e) => {
      orig.onMouseEnter?.(e);
      if (content) setAnchor(e.currentTarget);
    },
    onMouseLeave: (e) => {
      orig.onMouseLeave?.(e);
      setAnchor(null);
    },
    onFocus: (e) => {
      orig.onFocus?.(e);
      if (content && e.currentTarget.matches?.(':focus-visible')) {
        setAnchor(e.currentTarget);
      }
    },
    onBlur: (e) => {
      orig.onBlur?.(e);
      setAnchor(null);
    },
    onMouseDown: (e) => {
      orig.onMouseDown?.(e);
      setAnchor(null);
    },
  });

  return (
    <>
      {cloned}
      <FloatingTip anchor={content ? anchor : null} placement={placement} id={tipId}>
        {content}
      </FloatingTip>
    </>
  );
};
