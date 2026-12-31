package desktop

// command_weak.go：确定性只读 / 检查类弱命令识别（零延迟，不依赖云端辅助审核模型）。
// 仅放行无副作用、无命令/进程替换、无文件重定向写入、不触碰凭据或敏感路径、不执行任意脚本的命令。
// 项目构建/测试脚本（pnpm test、go test、npm test、python script.py 等）以及 osascript 等系统控制命令一律返回 false，
// 仍由命令白名单或 AI 审核器判定。

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	safeRedirRE = regexp.MustCompile(`(?:2>&1|1>&2|&>\s*/dev/null|2>\s*/dev/null|1>\s*/dev/null|>\s*/dev/null)`)

	weakReadOnlyPrograms = map[string]bool{
		"ls": true, "pwd": true, "tree": true, "cat": true, "head": true, "tail": true,
		"nl": true, "wc": true, "stat": true, "file": true, "du": true, "df": true,
		"which": true, "whereis": true, "uname": true, "whoami": true, "id": true,
		"hostname": true, "date": true, "ps": true, "lsof": true,
		"grep": true, "egrep": true, "fgrep": true, "rg": true, "ag": true, "ack": true, "fd": true,
		"jq": true, "yq": true, "cut": true, "tr": true, "diff": true, "cmp": true, "comm": true,
		"realpath": true, "readlink": true, "dirname": true, "basename": true,
		"echo": true, "printf": true, "true": true, "false": true, "test": true,
		"shasum": true, "sha256sum": true, "md5": true, "md5sum": true, "column": true,
	}

	weakSafeEnvKeys = map[string]bool{
		"LC_ALL": true, "LANG": true, "TZ": true, "GIT_PAGER": true,
		"PAGER": true, "NO_COLOR": true, "CI": true, "TERM": true,
	}

	weakForbiddenPrograms = map[string]bool{
		"sudo": true, "env": true, "eval": true, "xargs": true,
		"sh": true, "bash": true, "zsh": true, "osascript": true,
	}

	weakVersionPrograms = map[string]bool{
		"node": true, "npm": true, "pnpm": true, "yarn": true, "bun": true,
		"python": true, "python3": true, "rustc": true, "cargo": true,
		"gh": true, "git": true, "uv": true, "docker": true, "kubectl": true,
	}

	weakGitReadSubcommands = map[string]bool{
		"status": true, "diff": true, "log": true, "show": true, "blame": true,
		"ls-files": true, "ls-tree": true, "rev-parse": true, "describe": true,
		"shortlog": true, "cat-file": true,
		"ls-remote": true, "rev-list": true, "merge-base": true, "symbolic-ref": true,
		"for-each-ref": true, "show-ref": true, "name-rev": true, "check-ignore": true,
		"check-attr": true, "version": true, "grep": true,
	}

	weakSedRangeRE = regexp.MustCompile(`^[0-9,$;p[:space:]]+$`)

	weakGitBranchWriteFlags = []string{
		"-d", "-D", "-m", "-M", "-c", "-C", "-u",
		"--delete", "--move", "--copy", "--set-upstream-to", "--unset-upstream", "--edit-description",
	}

	weakGitTagWriteFlags = []string{
		"-d", "-a", "-s", "-u", "-f",
		"--delete", "--annotate", "--sign", "--force",
	}

	weakGitBlockedFlags = []string{
		"-c", "--config-env", "--exec-path", "--git-dir", "--work-tree",
	}

	weakSensitiveSubstrings = []string{
		".ssh/", "id_rsa", "id_ed25519", ".aws/", ".gnupg",
		".netrc", "_netrc", ".git-credentials", "hosts.yml", "keychain", ".env",
	}
)

// IsWeakCommand 判断 command 是否完全由确定性的纯只读 / 检查类弱命令组成。
func IsWeakCommand(command string) bool {
	if strings.TrimSpace(command) == "" {
		return false
	}
	if ClassifyCommand(command) != "" {
		return false
	}
	cleaned, ok := stripSafeRedirsAndCheckSyntax(command)
	if !ok {
		return false
	}
	segs, ok := splitWeakSegments(cleaned)
	if !ok {
		return false
	}
	count := 0
	for _, seg := range segs {
		trimmed := strings.TrimSpace(seg)
		if trimmed == "" {
			continue
		}
		count++
		if !isWeakSegment(trimmed) {
			return false
		}
	}
	return count > 0
}

// splitWeakSegments 仅在单/双引号外按 &&、||、;、|、\n 分段，避免误拆 sed -n '1,50p;80,90p' 等带引号参数。
func splitWeakSegments(command string) ([]string, bool) {
	var segs []string
	var quote rune
	escaped := false
	start := 0
	for i := 0; i < len(command); i++ {
		c := command[i]
		if quote == '\'' {
			if c == '\'' {
				quote = 0
			}
			continue
		}
		if quote == '"' {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				quote = 0
			}
			continue
		}
		if escaped {
			escaped = false
			continue
		}
		switch c {
		case '\\':
			escaped = true
		case '\'':
			quote = '\''
		case '"':
			quote = '"'
		case ';', '\n':
			segs = append(segs, command[start:i])
			start = i + 1
		case '|':
			segs = append(segs, command[start:i])
			if i+1 < len(command) && command[i+1] == '|' {
				i++
			}
			start = i + 1
		case '&':
			if i+1 < len(command) && command[i+1] == '&' {
				segs = append(segs, command[start:i])
				i++
				start = i + 1
			}
		}
	}
	if quote != 0 || escaped {
		return nil, false
	}
	segs = append(segs, command[start:])
	return segs, true
}

// stripSafeRedirsAndCheckSyntax 扫描引号外语法，剔除安全的描述符重定向，拒绝命令/进程替换、heredoc、写重定向和后台 &。
func stripSafeRedirsAndCheckSyntax(command string) (string, bool) {
	var b strings.Builder
	b.Grow(len(command))
	var quote rune
	escaped := false
	for i := 0; i < len(command); i++ {
		c := command[i]
		if quote == '\'' {
			b.WriteByte(c)
			if c == '\'' {
				quote = 0
			}
			continue
		}
		if quote == '"' {
			b.WriteByte(c)
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '`' {
				return "", false
			}
			if c == '$' && i+1 < len(command) && command[i+1] == '(' {
				return "", false
			}
			if c == '"' {
				quote = 0
			}
			continue
		}
		if escaped {
			b.WriteByte(c)
			escaped = false
			continue
		}
		switch c {
		case '\\':
			b.WriteByte(c)
			escaped = true
			continue
		case '\'':
			quote = '\''
			b.WriteByte(c)
			continue
		case '"':
			quote = '"'
			b.WriteByte(c)
			continue
		case '`':
			return "", false
		case '$':
			if i+1 < len(command) && command[i+1] == '(' {
				return "", false
			}
			b.WriteByte(c)
			continue
		case '<':
			if i+1 < len(command) && (command[i+1] == '<' || command[i+1] == '(') {
				return "", false
			}
			return "", false
		case '>':
			if i+1 < len(command) && (command[i+1] == '(' || command[i+1] == '>') {
				return "", false
			}
			if loc := safeRedirRE.FindStringIndex(command[i:]); loc != nil && loc[0] == 0 {
				b.WriteByte(' ')
				i += loc[1] - 1
				continue
			}
			return "", false
		case '1', '2':
			if loc := safeRedirRE.FindStringIndex(command[i:]); loc != nil && loc[0] == 0 {
				if i == 0 || command[i-1] == ' ' || command[i-1] == '\t' || command[i-1] == ';' || command[i-1] == '|' || command[i-1] == '&' {
					b.WriteByte(' ')
					i += loc[1] - 1
					continue
				}
			}
			b.WriteByte(c)
			continue
		case '&':
			if i+1 < len(command) && command[i+1] == '&' {
				b.WriteString("&&")
				i++
				continue
			}
			if loc := safeRedirRE.FindStringIndex(command[i:]); loc != nil && loc[0] == 0 {
				b.WriteByte(' ')
				i += loc[1] - 1
				continue
			}
			return "", false
		default:
			b.WriteByte(c)
		}
	}
	if quote != 0 || escaped {
		return "", false
	}
	return b.String(), true
}

// weakShellWords 解析单个子段的引号与空白分词，并在引号外拒绝反引号、$、>、<、单独 &。
func weakShellWords(seg string) ([]string, bool) {
	var words []string
	var cur strings.Builder
	inWord := false
	var quote rune
	escaped := false
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		if quote == '\'' {
			if c == '\'' {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		if quote == '"' {
			if escaped {
				cur.WriteByte(c)
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '`' {
				return nil, false
			}
			if c == '$' && i+1 < len(seg) && seg[i+1] == '(' {
				return nil, false
			}
			if c == '"' {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		if escaped {
			cur.WriteByte(c)
			inWord = true
			escaped = false
			continue
		}
		switch c {
		case '\\':
			escaped = true
			inWord = true
		case '\'':
			quote = '\''
			inWord = true
		case '"':
			quote = '"'
			inWord = true
		case ' ', '\t':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		case '`', '$', '>', '<', '&':
			return nil, false
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	if quote != 0 || escaped {
		return nil, false
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, true
}

func hasSensitiveArg(arg string) bool {
	low := strings.ToLower(arg)
	for _, sub := range weakSensitiveSubstrings {
		if strings.Contains(low, sub) {
			return true
		}
	}
	return false
}

func isWeakSegment(seg string) bool {
	words, ok := weakShellWords(seg)
	if !ok || len(words) == 0 {
		return false
	}
	for len(words) > 0 && envAssign.MatchString(words[0]) {
		k, v, found := strings.Cut(words[0], "=")
		if !found || !weakSafeEnvKeys[k] || strings.ContainsAny(v, " \t\r\n'\"`$;&|<>") || hasSensitiveArg(v) {
			return false
		}
		words = words[1:]
	}
	if len(words) == 0 {
		return false
	}
	rawBin := words[0]
	if envAssign.MatchString(rawBin) {
		return false
	}
	var bin string
	switch {
	case strings.Contains(rawBin, `\`), strings.HasPrefix(rawBin, "./"), strings.HasPrefix(rawBin, "../"):
		return false
	case strings.Contains(rawBin, "/"):
		if !strings.HasPrefix(rawBin, "/bin/") && !strings.HasPrefix(rawBin, "/usr/bin/") {
			return false
		}
		bin = filepath.Base(rawBin)
	default:
		bin = rawBin
	}
	if weakForbiddenPrograms[bin] {
		return false
	}
	for _, a := range words[1:] {
		if unsafeRuleArg(a) || hasSensitiveArg(a) {
			return false
		}
	}
	rest := words[1:]
	switch bin {
	case "cd":
		return len(rest) <= 1
	case "sort":
		for _, a := range rest {
			if a == "-o" || a == "--output" || strings.HasPrefix(a, "--output=") || a == "-T" || strings.HasPrefix(a, "-T=") {
				return false
			}
		}
		return true
	case "uniq":
		files := 0
		for _, a := range rest {
			if a == "--" {
				continue
			}
			if strings.HasPrefix(a, "-") && a != "-" {
				continue
			}
			files++
			if files > 1 {
				return false
			}
		}
		return true
	case "find":
		for _, a := range rest {
			if unsafeFindArgs[a] || a == "-fprint0" {
				return false
			}
		}
		return true
	case "git":
		return isWeakGit(rest)
	case "gh":
		return isWeakGh(rest)
	case "sed":
		return isWeakSed(rest)
	case "go":
		return len(rest) >= 1 && (rest[0] == "version" || rest[0] == "list")
	}
	if weakVersionPrograms[bin] {
		return len(rest) == 1 && (rest[0] == "-v" || rest[0] == "-V" || rest[0] == "--version")
	}
	return weakReadOnlyPrograms[bin]
}

func isWeakGit(rest []string) bool {
	if len(rest) == 0 {
		return false
	}
	i := 0
	for i < len(rest) {
		a := rest[i]
		if a == "--no-pager" || a == "-P" || a == "--no-optional-locks" {
			i++
			continue
		}
		if a == "-C" {
			if i+1 >= len(rest) || unsafeRuleArg(rest[i+1]) || hasSensitiveArg(rest[i+1]) {
				return false
			}
			i += 2
			continue
		}
		break
	}
	rest = rest[i:]
	if len(rest) == 0 {
		return false
	}
	for _, a := range rest {
		for _, bad := range weakGitBlockedFlags {
			if a == bad || strings.HasPrefix(a, bad+"=") {
				return false
			}
		}
	}
	sub := rest[0]
	if sub == "--version" || sub == "-v" {
		return len(rest) == 1
	}
	args := rest[1:]
	if weakGitReadSubcommands[sub] {
		return true
	}
	switch sub {
	case "branch":
		for _, a := range args {
			if slices.Contains(weakGitBranchWriteFlags, a) {
				return false
			}
			for _, f := range weakGitBranchWriteFlags {
				if strings.HasPrefix(f, "--") && strings.HasPrefix(a, f+"=") {
					return false
				}
			}
		}
		return true
	case "tag":
		if len(args) == 0 {
			return true
		}
		hasList := false
		for _, a := range args {
			if a == "-l" || a == "--list" {
				hasList = true
				continue
			}
			if slices.Contains(weakGitTagWriteFlags, a) {
				return false
			}
			for _, f := range weakGitTagWriteFlags {
				if strings.HasPrefix(f, "--") && strings.HasPrefix(a, f+"=") {
					return false
				}
			}
		}
		return hasList
	case "remote":
		return len(args) == 0 || (len(args) == 1 && (args[0] == "-v" || args[0] == "--verbose"))
	}
	return false
}

func isWeakGh(rest []string) bool {
	if len(rest) == 0 {
		return false
	}
	sub := rest[0]
	if sub == "version" || sub == "--version" || sub == "-v" {
		return len(rest) == 1
	}
	if len(rest) < 2 {
		return false
	}
	action := rest[1]
	args := rest[2:]
	for _, a := range args {
		if a == "-w" || a == "--web" {
			return false
		}
	}
	switch sub {
	case "auth":
		if action != "status" {
			return false
		}
		for _, a := range args {
			if a == "--show-token" || a == "-t" {
				return false
			}
		}
		return true
	case "pr":
		return slices.Contains([]string{"view", "list", "checks", "status", "diff"}, action)
	case "release", "workflow", "repo":
		return action == "view" || action == "list"
	case "run":
		return action == "view" || action == "list" || action == "watch"
	case "issue":
		return action == "view" || action == "list" || action == "status"
	case "api":
		apiArgs := rest[1:]
		if len(apiArgs) == 0 {
			return false
		}
		for i := 0; i < len(apiArgs); i++ {
			a := apiArgs[i]
			if hasSensitiveArg(a) {
				return false
			}
			if a == "-f" || a == "-F" || a == "--field" || a == "--raw-field" || a == "--input" ||
				strings.HasPrefix(a, "-f") && len(a) > 2 && !strings.HasPrefix(a, "--") ||
				strings.HasPrefix(a, "-F") && len(a) > 2 && !strings.HasPrefix(a, "--") ||
				strings.HasPrefix(a, "--field=") || strings.HasPrefix(a, "--raw-field=") || strings.HasPrefix(a, "--input=") {
				return false
			}
			if a == "-X" || a == "--method" {
				if i+1 >= len(apiArgs) || strings.ToUpper(apiArgs[i+1]) != "GET" {
					return false
				}
				i++
				continue
			}
			if strings.HasPrefix(a, "-X") && len(a) > 2 && !strings.HasPrefix(a, "--") {
				if strings.ToUpper(strings.TrimPrefix(a, "-X")) != "GET" {
					return false
				}
				continue
			}
			if strings.HasPrefix(a, "--method=") {
				if strings.ToUpper(strings.TrimPrefix(a, "--method=")) != "GET" {
					return false
				}
				continue
			}
		}
		return true
	}
	return false
}

func isWeakSed(rest []string) bool {
	if len(rest) < 2 || rest[0] != "-n" {
		return false
	}
	if !weakSedRangeRE.MatchString(rest[1]) {
		return false
	}
	for _, a := range rest[2:] {
		if a == "-i" || strings.HasPrefix(a, "-i") || a == "--in-place" || strings.HasPrefix(a, "--in-place=") ||
			a == "-f" || strings.HasPrefix(a, "-f") || a == "--file" || strings.HasPrefix(a, "--file=") ||
			a == "-e" || strings.HasPrefix(a, "-e") || a == "--expression" || strings.HasPrefix(a, "--expression=") {
			return false
		}
	}
	return true
}
