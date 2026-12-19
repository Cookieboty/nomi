/** 文件预览与对话代码块共用按需加载的语法高亮服务。 */
export {
  isHighlighterReady,
  loadHighlighter,
  rehypeHighlightShared,
  subscribeHighlighter,
  highlightCode as highlightPreviewCode,
} from '../../utils/markdownHighlight';
export type { HastNode } from '../../utils/markdownHighlight';
