---
'@nomi-ai/desktop-go': patch
---

fix(desktop-go): 火山方舟生图按模型能力决定是否发送 sequential_image_generation。支持该参数的 Seedream 4.0、4.5 和 5.0 lite 仍发送 disabled；Seedream 5.5、5.0 pro、5.0 flash 以及无法从模型名判断能力的请求不再携带该参数，避免返回 400（#576）。
