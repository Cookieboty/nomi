---
'@nomi-ai/ai-chat': patch
'@nomi-ai/desktop-go': patch
---

**chat,desktop-go:** keep the session list equal to what is on disk across restarts — the kernel drops index rows that a deletion fence already covers (and heals the index at startup, while the writer lock now waits instead of failing), and a state snapshot taken while writes were still landing can no longer replace the view index, so a just-created conversation is no longer lost and a just-deleted one no longer comes back. Permanent delete also waits for the kernel to confirm: when the write does not land (retries exhausted, rejected, or the window has no kernel) the row is put back in the list instead of disappearing until the next restart. Store delete/fence/heal steps are now logged, so a failed delete is visible in `userData/logs`.

**desktop-go:** permanent delete no longer gets stuck on legacy image history — a chat that merely mentions a `chat-asset://images/...` link as an example used to make the pre-delete reconcile fail with `attachment_not_found`, which blocked every delete (and every append on that conversation). Only real legacy aliases are migrated now, links whose image is not on disk are skipped, and a reconcile failure is logged instead of vanishing.
