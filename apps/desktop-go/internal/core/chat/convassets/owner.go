package convassets

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// BotManualConversationPrefix identifies manual Bot runtime conversations whose
// attachments are stored under a safe deterministic owner id.
const BotManualConversationPrefix = "bot:manual:"

// BotAttachmentOwnerID mirrors the frontend owner namespace used when a Bot
// composer imports an attachment. Bot runtime conversation ids contain ':',
// while convassets intentionally accepts only safe ids.
func BotAttachmentOwnerID(botID string) string {
	if botID == "" {
		return "bot_manual_unknown"
	}
	if len(botID) <= 180 && botID != "unknown" && !strings.HasPrefix(botID, "u_") && !strings.HasPrefix(botID, "h_") {
		safe := true
		for i := 0; i < len(botID); i++ {
			c := botID[i]
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
				safe = false
				break
			}
		}
		if safe {
			return "bot_manual_" + botID
		}
	}
	raw := []byte(botID)
	if len(raw) <= 93 {
		return "bot_manual_u_" + hex.EncodeToString(raw)
	}
	sum := sha256.Sum256(raw)
	return "bot_manual_h_" + hex.EncodeToString(sum[:])
}

// ResolveOwner maps a runtime conversation id to the underlying convassets
// owner namespace. The boolean result reports whether Bot namespace mapping applied.
func ResolveOwner(conversationID string) (string, bool) {
	if !strings.HasPrefix(conversationID, BotManualConversationPrefix) {
		return conversationID, false
	}
	return BotAttachmentOwnerID(strings.TrimPrefix(conversationID, BotManualConversationPrefix)), true
}
