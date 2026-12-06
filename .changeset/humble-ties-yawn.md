---
---

chore(ci): empty changeset for CI no longer pulling Git LFS

日常 CI / 打包不再 checkout Git LFS 对象；角色包校验遇到 LFS 指针按「本地没有的远程素材」处理，
不产生用户可见的发布内容，因此不加版本。
