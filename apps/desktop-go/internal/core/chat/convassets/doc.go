// Package convassets provides the storage foundation for conversation-owned
// immutable attachments. It is not yet wired into the production composer,
// model runtime, export UI or conversation delete operation.
//
// Ownership is represented by per-conversation references. Physical objects are
// addressed by SHA-256 and never selected using a path from message text. All
// operations share a short OS lock and reload their ownership index, including
// operations performed by different processes or Store instances. An export
// holds that lock while streaming its frozen snapshot.
//
// Export and DecodeArchive implement the resource container, not a replacement
// for runtime checkpoint serialization or driver migration. The caller must
// supply an authorized, consistent full conversation snapshot, reconcile every
// legacy/file/image reference, and atomically publish only a successful export.
// ImportArchive validates resources before publishing their references; the
// conversation authority must commit the associated records or roll back the
// new conversation if its commit fails.
package convassets
