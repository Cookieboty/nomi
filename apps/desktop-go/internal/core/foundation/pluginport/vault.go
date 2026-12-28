package pluginport

// VaultImageItem is a host-agnostic summary of a generated image exposed to Artifact Library plugins.
type VaultImageItem struct {
	File           string   `json:"file"`
	Source         string   `json:"source"`
	CreatedAt      int64    `json:"createdAt"`
	Bytes          int64    `json:"bytes"`
	Model          string   `json:"model,omitempty"`
	Prompt         string   `json:"prompt,omitempty"`
	Aspect         string   `json:"aspect,omitempty"`
	ConversationID string   `json:"conversationId,omitempty"`
	ProjectID      string   `json:"projectId,omitempty"`
	Category       string   `json:"category"`
	Tags           []string `json:"tags"`
	Width          int      `json:"width,omitempty"`
	Height         int      `json:"height,omitempty"`
}

// VaultImagePort abstracts generated image operations across bounded contexts without import cycles.
type VaultImagePort interface {
	ListImages() []VaultImageItem
	ReadImageDataURL(file string) (string, error)
	DeleteImage(file string) error
	UpdateImageCategory(file, category string) error
}
