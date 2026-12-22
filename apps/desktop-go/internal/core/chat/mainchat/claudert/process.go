package claudert

import (
	"os"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/procutil"
)

func killGroup(pid int)                                   { procutil.KillGroup(pid) }
func groupGone(pid int) bool                              { return procutil.GroupGone(pid) }
func directoryIdentity(path string, info os.FileInfo) string { return procutil.DirectoryIdentity(path, info) }
