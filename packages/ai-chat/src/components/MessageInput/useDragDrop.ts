import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react';

import {
  currentHostDropTargetId,
  hostDropTargetId,
  isGoHost,
  onHostOnlyFiles,
  setCurrentHostDropTarget,
} from '../../services/api';
import type { HostDroppedFile } from '../../services/api';

function isOnlyVisibleComposer(element: HTMLElement | null): boolean {
  const visible = Array.from(document.querySelectorAll('[data-nomi-composer-drop-target]')).filter(
    (node) => !node.closest('[hidden], [inert], [aria-hidden="true"]'),
  );
  return visible.length === 1 && visible[0] === element;
}

export function useDragDrop(
  takeFiles: (list: File[]) => boolean,
  takeHostFiles: (list: HostDroppedFile[]) => Promise<void>,
  containerRef: RefObject<HTMLElement | null>,
  dropTargetId: string,
) {
  const [dragOver, setDragOver] = useState(false);

  const takeHostFilesRef = useRef(takeHostFiles);
  useLayoutEffect(() => {
    takeHostFilesRef.current = takeHostFiles;
  }, [takeHostFiles]);

  useEffect(
    () =>
      onHostOnlyFiles((list, target) => {
        const targetId = target ? hostDropTargetId(target) : currentHostDropTargetId();
        if (targetId ? targetId !== dropTargetId : !isOnlyVisibleComposer(containerRef.current)) {
          return;
        }
        setDragOver(false);
        void takeHostFilesRef.current(list);
      }),
    [containerRef, dropTargetId],
  );

  // Wails native drag events add the active class to the exact data-file-drop-target element.
  useEffect(() => {
    if (!isGoHost() || typeof MutationObserver === 'undefined') return;
    const element = containerRef.current;
    if (!element) return;
    const body = document.body;
    const sync = () => {
      const exactActive = element.classList.contains('file-drop-target-active');
      const bodyFallbackActive =
        !exactActive &&
        Boolean(body?.classList.contains('file-drop-target-active')) &&
        isOnlyVisibleComposer(element);
      setDragOver(exactActive || bodyFallbackActive);
      if (exactActive) {
        setCurrentHostDropTarget(dropTargetId);
      } else if (bodyFallbackActive) {
        setCurrentHostDropTarget('');
      } else if (currentHostDropTargetId() === dropTargetId) {
        setCurrentHostDropTarget('');
      }
    };
    const mo = new MutationObserver(sync);
    mo.observe(element, { attributes: true, attributeFilter: ['class'] });
    if (body) mo.observe(body, { attributes: true, attributeFilter: ['class'] });
    sync();
    return () => mo.disconnect();
  }, [containerRef, dropTargetId]);

  const takeFilesRef = useRef(takeFiles);
  useLayoutEffect(() => {
    takeFilesRef.current = takeFiles;
  }, [takeFiles]);

  useEffect(() => {
    const element = containerRef.current;
    if (!element) return;

    const hasFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes('Files');
    const onDragEnter = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
      setCurrentHostDropTarget(dropTargetId);
      if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
      setDragOver(true);
    };
    const onDragOver = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
      setCurrentHostDropTarget(dropTargetId);
      if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
      setDragOver(true);
    };
    const onDragLeave = (e: DragEvent) => {
      const next = e.relatedTarget;
      if (!(next instanceof Node) || !element.contains(next)) setDragOver(false);
    };
    const onDrop = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
      setCurrentHostDropTarget(dropTargetId);
      setDragOver(false);
      takeFilesRef.current(Array.from(e.dataTransfer?.files ?? []));
    };

    // Keep window-wide drops for a single visible composer. Never guess between
    // multiple composers or intercept a drop already handled by another target.
    const onWindowDrag = (e: DragEvent) => {
      if (!hasFiles(e) || e.defaultPrevented) return;
      if (e.target instanceof Element && e.target.closest('[data-nomi-composer-drop-target]')) {
        return;
      }
      if (!isOnlyVisibleComposer(element)) return;
      if (e.type === 'drop') onDrop(e);
      else onDragOver(e);
    };
    const onWindowLeave = (e: DragEvent) => {
      if (!e.relatedTarget) setDragOver(false);
    };

    element.addEventListener('dragenter', onDragEnter);
    element.addEventListener('dragover', onDragOver);
    element.addEventListener('dragleave', onDragLeave);
    element.addEventListener('drop', onDrop);
    window.addEventListener('dragover', onWindowDrag);
    window.addEventListener('drop', onWindowDrag);
    window.addEventListener('dragleave', onWindowLeave);
    return () => {
      element.removeEventListener('dragenter', onDragEnter);
      element.removeEventListener('dragover', onDragOver);
      element.removeEventListener('dragleave', onDragLeave);
      element.removeEventListener('drop', onDrop);
      window.removeEventListener('dragover', onWindowDrag);
      window.removeEventListener('drop', onWindowDrag);
      window.removeEventListener('dragleave', onWindowLeave);
    };
  }, [containerRef, dropTargetId]);

  return dragOver;
}
