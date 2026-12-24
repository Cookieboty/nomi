// @vitest-environment happy-dom
/** Nomi 生视频工具（video_generate）的结果：视频用带控制条的 <video> 直接显示，和生图结果一样 */
import { cleanup, render } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it } from 'vitest';

import { Markdown } from '../src/components/Conversation/Markdown';
import { generatedVideoOf, ToolCallRow } from '../src/components/Conversation/ToolTimeline';
import { splitMinimalTurn } from '../src/utils/minimalTurn';
import { shapeTimeline } from '../src/utils/timelineShape';
import type { TimelineItem, ToolCall } from '../src/utils/toolTrace';

const videoCall = (o: Partial<ToolCall> = {}): ToolCall => ({
  id: 'v1',
  name: 'video_generate',
  status: 'done',
  input: JSON.stringify({ prompt: 'a cat runs' }),
  output: JSON.stringify({
    ok: true,
    data: { url: 'chat-asset://videos/nomi-123.mp4', model: 'bailian/wan2.6-t2v' },
  }),
  ...o,
});

afterEach(cleanup);

describe('生视频结果', () => {
  it('完成后在这一步下面显示带控制条的视频', () => {
    const r = render(<ToolCallRow call={videoCall()} />);
    const v = r.getByTestId('tool-generated-video').querySelector('video')!;
    expect(v.getAttribute('src')).toContain('videos/nomi-123.mp4');
    expect(v.hasAttribute('controls')).toBe(true);
    expect(r.queryByTestId('tool-generated-image')).toBeNull();
    expect(r.getByTestId('tool-generated-model').textContent).toContain('wan2.6-t2v');
  });

  it('极简模式折叠步骤里不重复显示；运行中 / 失败不显示', () => {
    const r = render(<ToolCallRow call={videoCall()} hideGeneratedImage />);
    expect(r.queryByTestId('tool-generated-video')).toBeNull();
    expect(generatedVideoOf(videoCall({ status: 'running' }))).toBeNull();
    expect(generatedVideoOf(videoCall({ status: 'error', output: 'boom' }))).toBeNull();
    expect(generatedVideoOf(videoCall({ name: 'image_generate' }))).toBeNull();
  });

  it('极简模式把成功生成的视频和图片一样外显', () => {
    const v = videoCall();
    const split = splitMinimalTurn([
      {
        type: 'activity',
        items: [
          { type: 'call', call: { id: 'c1', name: 'read_file', status: 'done', output: 'ok' } },
          { type: 'call', call: v },
        ],
      },
      { type: 'text', text: '做好了。' },
    ]);
    expect(split.generatedImages).toEqual([v]);
  });

  it('时间线里生视频结果单独显示，不收进活动分组', () => {
    const items: TimelineItem[] = [
      { type: 'call', call: { id: 'c1', name: 'read_file', status: 'done', output: 'ok' } },
      { type: 'call', call: { id: 'c2', name: 'read_file', status: 'done', output: 'ok' } },
      { type: 'call', call: videoCall() },
    ];
    const shaped = shapeTimeline(items, 'normal');
    expect(shaped.some((it) => it.type === 'call' && it.call.name === 'video_generate')).toBe(true);
  });

  it('委派结果里带回的视频地址按视频播放，不当图片', () => {
    const r = render(<Markdown text={'![video 1](chat-asset://videos/nomi-9.mp4)'} settled />);
    const v = r.container.querySelector('video');
    expect(v?.getAttribute('src')).toContain('videos/nomi-9.mp4');
    expect(v?.hasAttribute('controls')).toBe(true);
    expect(r.container.querySelector('img')).toBeNull();
  });
});
