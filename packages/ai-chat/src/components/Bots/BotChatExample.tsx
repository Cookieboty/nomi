import { Button, Icon, t, useLocale } from '@nomi-ai/ui';
import { IconArrowDown, IconRefresh } from '@tabler/icons-react';
import React, { useRef, useState } from 'react';

import { api, hasTransport } from '../../services/api';

import styles from './BotChatPanel.module.css';
import type { BotSpec } from './DagEditor/types';

// Only standalone example requests use the shortcut; other questions go to intent recognition.
export function isExampleRequest(text: string) {
  return (
    text === t('ui.bots.chat-quick-prompt-2') ||
    /^(?:请|能不能|可以)?(?:给我|帮我)?(?:举|给|来|展示)(?:一?个|一下)?(?:使用|输入|任务)?(?:例子|示例|样例)(?:吗|吧|看看)?[。？?！!]*$|^(?:(?:show|give) me )?(?:an? )?(?:sample|example)(?: (?:task|input))?[.!?]*$/iu.test(
      text,
    )
  );
}

type Example = { input: string; result: string };
type Preview = 'loading' | 'failed' | Example;

export function useChatExample(bot: BotSpec, workflowId?: string) {
  const locale = useLocale();
  const [preview, setPreview] = useState<Preview | null>(null);
  const generation = useRef(0);
  const close = () => {
    generation.current++;
    setPreview(null);
  };
  const show = async () => {
    if (preview === 'loading') return;
    const request = ++generation.current;
    setPreview('loading');
    let next: Preview = 'failed';
    try {
      if (bot.id && hasTransport()) {
        next = await api.bots.example({
          botId: bot.id,
          workflowId,
          language: locale === 'en' ? 'en' : 'zh',
        });
      }
    } catch {
      // A missing model must never cause a fallback to a live workflow run.
    }
    if (request !== generation.current) return;
    const target = bot.workflows?.find((w) => w.id === workflowId) ?? bot;
    if (
      next === 'failed' &&
      /会议纪要|会议记录|meeting (notes|minutes)/i.test(
        target.name + ' ' + (target.description ?? ''),
      )
    ) {
      next = {
        input: t('ui.bots.chat-example-notes-input'),
        result: t('ui.bots.chat-example-notes-result'),
      };
    }
    setPreview(next);
  };
  return { preview, show, close };
}

export function BotChatExample({
  example,
  review,
  canFill,
  onFill,
}: {
  example: ReturnType<typeof useChatExample>;
  review: boolean;
  canFill: boolean;
  onFill: (text: string) => void;
}) {
  const { preview, show, close } = example;
  if (!preview) return null;
  return (
    <div className={styles.botReply} aria-live="polite" data-testid="bot-example">
      <div className={styles.exampleHeader}>
        <strong>{t('ui.bots.chat-example-label')}</strong>
        <Button size="sm" variant="ghost" onClick={close}>
          {t('ui.providers-schedule.close')}
        </Button>
      </div>
      {preview === 'loading' ? (
        <div role="status">{t('ui.bots.chat-example-loading')}</div>
      ) : preview === 'failed' ? (
        <>
          <div role="alert">{t('ui.bots.chat-example-failed')}</div>
          <div>
            <Button variant="secondary" size="sm" onClick={() => void show()}>
              <Icon icon={IconRefresh} size={14} />
              {t('ui.bots.chat-example-retry')}
            </Button>
          </div>
        </>
      ) : (
        <>
          <div className={styles.exampleLabel}>{t('ui.bots.chat-example-input')}</div>
          <div className={styles.botText}>{preview.input}</div>
          <div className={styles.exampleLabel}>{t('ui.bots.chat-example-result')}</div>
          <div className={styles.botText}>{preview.result}</div>
          {review && <div className={styles.exampleLabel}>{t('ui.bots.chat-example-review')}</div>}
          <div>
            <Button
              size="sm"
              variant="secondary"
              disabled={!canFill}
              onClick={() => {
                close();
                onFill(preview.input);
              }}
            >
              <Icon icon={IconArrowDown} size={14} />
              {t('ui.bots.chat-example-use')}
            </Button>
          </div>
        </>
      )}
    </div>
  );
}
