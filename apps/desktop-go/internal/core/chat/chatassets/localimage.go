package chatassets

// localimage.go：已下沉至 core/foundation/imgassets，此处保留转发以兼容现有引用方。

import "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/imgassets"

const LocalImageMaxBytes = imgassets.LocalImageMaxBytes

var ErrLocalImageDenied = imgassets.ErrLocalImageDenied

func LocalImagePath(src string) (string, bool) { return imgassets.LocalImagePath(src) }

func LocalImage(src string, dirOk func(dir string) bool) (string, error) {
	return imgassets.LocalImage(src, dirOk)
}

func localImageAllowed(dir string, dirOk func(string) bool) bool {
	return imgassets.LocalImageAllowed(dir, dirOk)
}
