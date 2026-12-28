package chatassets

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/imgassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

var vaultImageMimes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
	".avif": "image/avif",
}

// VaultPort exposes generated-image operations as a pluginport.VaultImagePort without import cycles.
func (l *Library) VaultPort() pluginport.VaultImagePort {
	return vaultAdapter{lib: l}
}

type vaultAdapter struct {
	lib *Library
}

func (a vaultAdapter) ListImages() []pluginport.VaultImageItem {
	if a.lib == nil {
		return []pluginport.VaultImageItem{}
	}
	items := a.lib.List()
	out := make([]pluginport.VaultImageItem, 0, len(items))
	for _, it := range items {
		tags := it.Tags
		if tags == nil {
			tags = []string{}
		}
		out = append(out, pluginport.VaultImageItem{
			File:           it.File,
			Source:         it.Source,
			CreatedAt:      it.CreatedAt,
			Bytes:          it.Bytes,
			Model:          it.Model,
			Prompt:         it.Prompt,
			Aspect:         it.Aspect,
			ConversationID: it.ConversationID,
			ProjectID:      it.ProjectID,
			Category:       it.Category,
			Tags:           tags,
			Width:          it.Width,
			Height:         it.Height,
		})
	}
	return out
}

func (a vaultAdapter) ReadImageDataURL(file string) (string, error) {
	if a.lib == nil {
		return "", os.ErrNotExist
	}
	if strings.ContainsAny(file, `/\`) || file != filepath.Base(file) {
		return "", os.ErrPermission
	}
	src := imgassets.SourceOf(file)
	if src == "" || src == userSource {
		return "", os.ErrPermission
	}
	mime, ok := vaultImageMimes[strings.ToLower(filepath.Ext(file))]
	if !ok {
		return "", errors.New("bad input")
	}
	realBase, err := filepath.EvalSymlinks(a.lib.imagesDir())
	if err != nil {
		return "", os.ErrNotExist
	}
	realTarget, err := filepath.EvalSymlinks(filepath.Join(realBase, file))
	if err != nil {
		return "", os.ErrNotExist
	}
	if !strings.HasPrefix(realTarget, realBase+string(filepath.Separator)) || filepath.Base(realTarget) != file {
		return "", os.ErrPermission
	}
	st, err := os.Stat(realTarget)
	if err != nil || st.IsDir() || st.Size() <= 0 || st.Size() > ImportMaxBytes {
		return "", os.ErrNotExist
	}
	data, err := os.ReadFile(realTarget)
	if err != nil {
		return "", err
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func (a vaultAdapter) DeleteImage(file string) error {
	if a.lib == nil {
		return os.ErrNotExist
	}
	if strings.ContainsAny(file, `/\`) || file != filepath.Base(file) {
		return os.ErrPermission
	}
	src := imgassets.SourceOf(file)
	if src == "" || src == userSource {
		return os.ErrPermission
	}
	if len(a.lib.Remove([]string{file})) == 0 {
		return os.ErrNotExist
	}
	return nil
}

func (a vaultAdapter) UpdateImageCategory(file, category string) error {
	if a.lib == nil {
		return os.ErrNotExist
	}
	if strings.ContainsAny(file, `/\`) || file != filepath.Base(file) {
		return os.ErrPermission
	}
	src := imgassets.SourceOf(file)
	if src == "" || src == userSource {
		return os.ErrPermission
	}
	_, err := a.lib.Update(file, Patch{Category: &category})
	return err
}
