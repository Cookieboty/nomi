package mainchat

import (
	"context"
	"encoding/base64"
	"fmt"

	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
)

func (r *Registry) snapshotImages(id string, images []string) ([]string, []string, error) {
	var out, notes []string
	for i, raw := range images {
		if strings.HasPrefix(raw, "conversation-attachment:") {
			ref := strings.TrimPrefix(raw, "conversation-attachment:")
			a, _, err := r.store.Assets().Read(id, ref)
			if err != nil {
				return nil, nil, err
			}
			out = append(out, raw)
			notes = append(notes, a.Name+": "+a.ID)
			continue
		}
		if !strings.HasPrefix(raw, "data:image/") {
			return nil, nil, fmt.Errorf("invalid image input")
		}
		parts := strings.SplitN(raw, ";base64,", 2)
		if len(parts) != 2 {
			return nil, nil, fmt.Errorf("invalid image input")
		}
		b, err := base64.StdEncoding.DecodeString(parts[1])
		if err != nil {
			return nil, nil, err
		}
		mime := strings.TrimPrefix(parts[0], "data:")
		ext := map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/webp": "webp", "image/gif": "gif"}[mime]
		if ext == "" {
			return nil, nil, fmt.Errorf("unsupported image type")
		}
		a, err := r.store.Assets().Import(id, "", fmt.Sprintf("image-%d.%s", i, ext), "upload", b)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, "conversation-attachment:"+a.ID)
		notes = append(notes, a.Name+": "+a.ID)
	}
	return out, notes, nil
}
func resolveCLIImages(s *convassets.Store, id string, images []string) ([]string, error) {
	out := append([]string(nil), images...)
	for i, raw := range out {
		if strings.HasPrefix(raw, "conversation-attachment:") {
			mime, b, err := s.ResolveImage(context.Background(), id, strings.TrimPrefix(raw, "conversation-attachment:"))
			if err != nil {
				return nil, err
			}
			out[i] = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
		}
	}
	return out, nil
}
