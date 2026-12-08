package tools

// ImageResult is a trusted, typed tool result. Only an opaque conversation-scoped
// reference is persisted; bytes are resolved at the final provider boundary.
type ImageResult struct {
	AttachmentID string
	MIME         string
	Description  string
}
