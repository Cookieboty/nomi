import { tIn, type Locale } from '@nomi-ai/ui';
import type { PhrasingContent } from 'mdast';
import remarkGfm from 'remark-gfm';
import remarkParse from 'remark-parse';
import { unified } from 'unified';

import type { ConvMessage } from '../types/conversation';

const parser = unified().use(remarkParse).use(remarkGfm);

// 只认整行标题或紧跟标题的冒号。正文里的「结论：…不建议…」不是下一步。
const STEP =
  /^(下一步(?:建议|行动)?|后续建议|建议|没做完的?|未完成(?:的|项)?|next steps?|suggestions?|not finished|todo|follow[- ]?up)(?:\s*[:：]\s*(.*))?$/i;
const PROPOSAL =
  /^(?:我建议(?!的)|建议(?=先)|下一步可以|如果你愿意[，,]\s*我可以|I (?:suggest|recommend)\s+)/i;
const NON_ACTION =
  /^(?:(?:先|目前|暂时|暂)?(?:无|没有|不|别|已)|是否|需要你|none\b|nothing\b|no\b|not\b|do not\b|don't\b|n\/a\b)/i;
// 「建议」也常用来引出分析，仅保留能直接用作请求的句子。
const REQUEST =
  /^(?:先|再|请|继续|检查|排查|修|补|验证|测试|更新|清理|添加|新增|实现|运行|执行|完善|优化|整理|重构|调整|给|为|把|将|用|写|生成|列出|对比|确认|分析|解释|提供|尝试|移除|改|重试|跑|[a-z]+\s)/i;

function plainText(node: PhrasingContent): string {
  switch (node.type) {
    case 'text':
    case 'inlineCode':
      return node.value;
    case 'strong':
    case 'emphasis':
    case 'link':
    case 'linkReference':
      return node.children.map(plainText).join('');
    case 'break':
      return '\n';
    default:
      return '';
  }
}

// 保留行内代码里的标识符和链接文字，跳过引用、代码示例、已勾选的任务与无关区块。
function* lines(text: string) {
  for (const block of parser.parse(text).children) {
    if (block.type === 'list') {
      for (const item of block.children) {
        const first = item.children[0];
        if (item.checked || first?.type !== 'paragraph' || first.children[0]?.type === 'inlineCode')
          continue;
        yield { kind: 'item', line: first.children.map(plainText).join('').trim() };
      }
    } else if (block.type === 'heading' || block.type === 'paragraph') {
      if (block.children[0]?.type !== 'inlineCode') {
        for (const line of block.children.map(plainText).join('').split(/\r?\n/)) {
          yield { kind: block.type, line: line.trim() };
        }
        continue;
      }
    }
    yield { kind: 'boundary', line: '' };
  }
}

const UNSAFE_TURN_ACTION =
  /^(?:sudo|git|npm|pnpm|yarn|bun|curl|wget|rm|mv|cp|chmod|chown|kill|pkill|docker|kubectl)\b|\b(?:approve|allow|grant|authorize)\b|同意|批准|授权/i;

function action(text: string): string | null {
  // 取完整的第一句，保留文件名里的点。没有合适的短句时不插入半截指令。
  const step = text
    .split(/。|[!！]|(?<!\.)\.(?=\s|$)/, 1)[0]!
    .trim()
    .replace(/^(?:我建议|建议|你可以|我可以|可以)\s*/, '')
    .replace(/\s+/g, ' ');
  if (
    step.length < 2 ||
    step.length > 72 ||
    NON_ACTION.test(step) ||
    UNSAFE_TURN_ACTION.test(step) ||
    !/^\p{L}/u.test(step) ||
    /[?？…`*]|\.\.\.|https?:\/\/|[:：，,]$/i.test(step)
  )
    return null;
  return step;
}

/** 只处理本轮最终回复，不回溯用户已经回应过的建议，也不读工具调用前的进度播报。 */
export function turnCompletion(message: ConvMessage | undefined, locale: Locale): string | null {
  if (
    !message ||
    message.role !== 'assistant' ||
    message.error ||
    message.stopped ||
    message.interrupted ||
    message.origin
  )
    return null;
  const breaks = message.textBreaks;
  const text = message.text.slice(breaks?.[breaks.length - 1] ?? 0);
  // 普通对话和超长日志不在输入框的渲染路径上做 Markdown 解析。
  if (
    text.length > 32_768 ||
    !/下一步|建议|没做完|未完成|我可以|审查|next step|suggest|recommend|not finished|todo|follow[- ]?up|review/i.test(
      text,
    )
  )
    return null;

  let section: 'next' | 'suggestion' | null = null;
  let proposal: string | null = null;
  let review = false;
  let mergeBlocked = false;
  for (const { kind, line } of lines(text)) {
    review ||= /审查|\breview\b/i.test(line);
    mergeBlocked ||=
      /不建议(?:直接|立即)?合并|暂不合并|\b(?:do not merge|not ready to merge)\b/i.test(line);
    const heading = STEP.exec(line);
    if (heading) {
      section = /^(?:后续建议|建议|suggestions?)$/i.test(heading[1]!) ? 'suggestion' : 'next';
      if (!heading[2]) continue;
    } else if (kind === 'heading' || kind === 'boundary') {
      section = null;
    }

    if (section) {
      const step = action(heading?.[2] ?? line);
      if (step && section === 'next') return step;
      if (step && REQUEST.test(step)) proposal ??= step;
      if (heading || kind !== 'item') section = null;
    } else if (PROPOSAL.test(line)) {
      const step = action(line.replace(PROPOSAL, ''));
      if (step && REQUEST.test(step)) proposal ??= step;
    }
  }

  // 审查结论明确阻止合并时，先询问方案，不把审查意见改写为修改或发布授权。
  return (
    proposal ??
    (review && mergeBlocked
      ? tIn(locale, 'ui.session-workspace.cli-task-completion-prompt-review')
      : null)
  );
}
