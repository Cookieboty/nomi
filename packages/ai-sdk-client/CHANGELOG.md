# @nomi-ai/ai-sdk-client

## 0.0.31

### Patch Changes

- a345bba: perf(desktop,ai-chat): optimize startup latency, transport resilience, composer UX and render performance
- 9e1ca34: feat(desktop,contract): add cross-machine relay host switching, static key links and headless nomi-daemon
- Updated dependencies [a345bba]
- Updated dependencies [9e1ca34]
  - @nomi-ai/contract@0.10.0

## 0.0.30

### Patch Changes

- Updated dependencies [4b7f3d2]
  - @nomi-ai/contract@0.9.4

## 0.0.29

### Patch Changes

- Updated dependencies
  - @nomi-ai/contract@0.9.3

## 0.0.28

### Patch Changes

- Updated dependencies
  - @nomi-ai/contract@0.9.2

## 0.0.27

### Patch Changes

- fix(chat,bots,plugins): 统一 Bot 附件归属与无头 CLI 附件读取、校验工作流可执行步骤并优化控制台与插件空间画板加载；按会话去重非破坏性授权并收紧浏览器接管权限；修复托管会话准备期取消竞态、ACP 启动失败分类及运行时友好错误提示。
- Updated dependencies [6a5cb86]
  - @nomi-ai/contract@0.9.1

## 0.0.26

### Patch Changes

- Updated dependencies [ca3da5b]
  - @nomi-ai/contract@0.9.0

## 0.0.25

### Patch Changes

- Updated dependencies [bcfa193]
  - @nomi-ai/contract@0.8.2

## 0.0.24

### Patch Changes

- Updated dependencies [22a442d]
- Updated dependencies
- Updated dependencies [a6654c7]
  - @nomi-ai/contract@0.8.1

## 0.0.23

### Patch Changes

- Updated dependencies [a83c8a3]
- Updated dependencies [fadb35d]
  - @nomi-ai/contract@0.8.0

## 0.0.22

### Patch Changes

- Updated dependencies [a1c2836]
  - @nomi-ai/contract@0.7.4

## 0.0.21

### Patch Changes

- fa75d20: fix(workbench): harden 2.6 plugin permissions, studio bridge scopes, bot governance, and workbench UI architecture
- Updated dependencies [56d2c38]
- Updated dependencies [50aab60]
- Updated dependencies [50aab60]
- Updated dependencies [50aab60]
- Updated dependencies [fa75d20]
- Updated dependencies [f5dba84]
- Updated dependencies [57a1799]
- Updated dependencies [0bde712]
- Updated dependencies [4df31a9]
- Updated dependencies [27a0013]
  - @nomi-ai/contract@0.7.3

## 0.0.20

### Patch Changes

- Updated dependencies [dc8166f]
- Updated dependencies [dc8166f]
- Updated dependencies [37cdbbe]
  - @nomi-ai/contract@0.7.2

## 0.0.19

### Patch Changes

- Updated dependencies [39d762b]
- Updated dependencies [31b0bdd]
  - @nomi-ai/contract@0.7.1

## 0.0.18

### Patch Changes

- Updated dependencies [2d77716]
- Updated dependencies
- Updated dependencies [869506c]
- Updated dependencies [8468513]
  - @nomi-ai/contract@0.7.0

## 0.0.17

### Patch Changes

- 4c6d49b: fix(chat): 新增 E_RUNTIME_UNRESOLVED 提示，恢复待确认时不再显示未知错误

  `ai-sdk-client` 的错误提示映射新增 `E_RUNTIME_UNRESOLVED`：标题「需要先确认会话恢复方式」、说明提示按恢复横幅选择处理方式后再发送，不再落到「发生了未知错误」的兜底文案。

- Updated dependencies [172955f]
- Updated dependencies [dad5a76]
  - @nomi-ai/contract@0.6.1

## 0.0.16

### Patch Changes

- Updated dependencies [5d4cf35]
- Updated dependencies [2350f3b]
- Updated dependencies [5e08e77]
- Updated dependencies [942bfc7]
- Updated dependencies [576c7db]
  - @nomi-ai/contract@0.6.0

## 0.0.15

### Patch Changes

- Updated dependencies [7dabf29]
- Updated dependencies [5b89e17]
  - @nomi-ai/contract@0.5.0

## 0.0.14

### Patch Changes

- Updated dependencies [888a5aa]
  - @nomi-ai/contract@0.4.1

## 0.0.13

### Patch Changes

- Updated dependencies [1d81b33]
- Updated dependencies [ac0eec6]
- Updated dependencies [2bf0124]
- Updated dependencies [ea7a7b2]
- Updated dependencies [0b0123e]
- Updated dependencies [46ed72b]
- Updated dependencies [edf6f55]
  - @nomi-ai/contract@0.4.0

## 0.0.12

### Patch Changes

- Updated dependencies
  - @nomi-ai/contract@0.3.4

## 0.0.11

### Patch Changes

- Updated dependencies
- Updated dependencies
  - @nomi-ai/contract@0.3.3

## 0.0.10

### Patch Changes

- Updated dependencies
- Updated dependencies
  - @nomi-ai/contract@0.3.2

## 0.0.9

### Patch Changes

- Updated dependencies [4d69529]
  - @nomi-ai/contract@0.3.1

## 0.0.8

### Patch Changes

- Updated dependencies [7885dae]
  - @nomi-ai/contract@0.3.0

## 0.0.7

### Patch Changes

- Updated dependencies
  - @nomi-ai/contract@0.2.2

## 0.0.6

### Patch Changes

- Updated dependencies [eb42c70]
- Updated dependencies [a520a7e]
  - @nomi-ai/contract@0.2.1

## 0.0.5

### Patch Changes

- Updated dependencies [c6854cb]
- Updated dependencies [c6854cb]
- Updated dependencies [c6854cb]
  - @nomi-ai/contract@0.2.0

## 0.0.4

### Patch Changes

- Updated dependencies [35ca37e]
  - @nomi-ai/contract@0.1.2

## 0.0.3

### Patch Changes

- Updated dependencies [5fe61e1]
- Updated dependencies [b27ece0]
  - @nomi-ai/contract@0.1.1

## 0.0.2

### Patch Changes

- f45b6ac: CLI-plugin review P0/P1: mapTools/AiSdkLlmProvider plumb `callerTabId` (ALS + ChatRequest.extra) so nested `delegate_to_cli` depth checks work on the production tool path; re-export `runWithToolCaller` / `getToolCallerTabId`.
- b2674bf: fix(sdk): IPC stream listeners are released as soon as a stream ends or fails (and on `dispose`), and `tts.stream(text, opts)` keeps its positional arguments (the request id travels in a separate envelope instead of being inserted in front of them).
- 3746bf4: fix(sdk): `useChat` now reads the real `ChatChunk` (`{type:'delta', content}`) instead of the non-existent `deltaText` field, so replies are no longer blank; `{type:'error'}` chunks surface as errors.
- Updated dependencies [bf74f72]
- Updated dependencies [1ec2af9]
- Updated dependencies [5a60967]
- Updated dependencies [0e6edc9]
- Updated dependencies [3cf04b1]
- Updated dependencies [ccbbfb9]
- Updated dependencies [5e21cdb]
- Updated dependencies [a98d631]
- Updated dependencies [9ea9699]
- Updated dependencies [ba7efe1]
- Updated dependencies [9165114]
- Updated dependencies [2603f92]
- Updated dependencies [7ad369f]
- Updated dependencies [16df054]
- Updated dependencies [4070aab]
- Updated dependencies [aa5a4cb]
- Updated dependencies [c0bc9ac]
- Updated dependencies [7abb8a5]
- Updated dependencies [7ecf142]
- Updated dependencies [172670d]
- Updated dependencies [7abb8a5]
- Updated dependencies [df95d1b]
- Updated dependencies [863dad7]
- Updated dependencies [42dc378]
- Updated dependencies [ccbbfb9]
- Updated dependencies [1ec2af9]
- Updated dependencies [1ec2af9]
- Updated dependencies [7200e84]
- Updated dependencies [2029912]
- Updated dependencies [dd5eec9]
- Updated dependencies [8559e9f]
- Updated dependencies [77062be]
- Updated dependencies [c004b2f]
- Updated dependencies [0211be6]
- Updated dependencies [e916b9e]
- Updated dependencies [25c09ad]
- Updated dependencies [a8eb3da]
- Updated dependencies [ab0a3db]
- Updated dependencies [568c407]
- Updated dependencies [c7f967c]
- Updated dependencies [89bbb9f]
- Updated dependencies [6de0750]
- Updated dependencies [0d9a30d]
- Updated dependencies [9e5b580]
- Updated dependencies [d3d1914]
- Updated dependencies [ab388c2]
- Updated dependencies [010c6a1]
- Updated dependencies [3197adc]
- Updated dependencies [6841bef]
- Updated dependencies [86e2ebd]
- Updated dependencies [d05e1ea]
- Updated dependencies [bb0e8c8]
- Updated dependencies [53a474c]
- Updated dependencies [85b017c]
- Updated dependencies [4e2760c]
- Updated dependencies [18b4428]
- Updated dependencies [f053e05]
- Updated dependencies [88bcadc]
- Updated dependencies [8314ee7]
- Updated dependencies [1735daf]
- Updated dependencies [241125e]
- Updated dependencies [b4f9ec9]
- Updated dependencies [d511566]
- Updated dependencies [4070aab]
  - @nomi-ai/contract@0.1.0
