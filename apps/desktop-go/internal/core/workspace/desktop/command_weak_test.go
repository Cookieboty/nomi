package desktop

import "testing"

func TestIsWeakCommand(t *testing.T) {
	allowed := []string{
		`grep -in 'export' frontend/src/features/operations/components/usage-report-page.tsx | head -25`,
		`ls -la`,
		`cd sub && git status`,
		`rg foo`,
		`find . -name '*.log'`,
		`git log -n 5`,
		`git diff --stat`,
		`git branch --list`,
		`git tag -l`,
		`git remote -v`,
		`node -v`,
		`python3 --version`,
		`go version`,
		`go list ./...`,
		`cat README.md | head -n 20 2>/dev/null`,
		`wc -l app.go 2>&1`,
		`uniq input.txt`,
		`sort input.txt`,
		`/usr/bin/grep foo bar.txt`,
	}
	for _, cmd := range allowed {
		if !IsWeakCommand(cmd) {
			t.Fatalf("expected weak command allowed: %q", cmd)
		}
	}

	denied := []string{
		``,
		`pnpm test`,
		`pnpm build`,
		`npm test`,
		`go test ./...`,
		`python script.py`,
		`osascript <<'APP'
tell application "Google Chrome" to get URL of active tab of window 1
APP`,
		`rm -rf a`,
		`find . -delete`,
		`find . -exec sh -c 'echo hi' \;`,
		`sort a -o b`,
		`uniq a b`,
		`cat ~/.ssh/id_rsa`,
		`cat .env`,
		`cat .env.local`,
		`cat ~/.git-credentials`,
		`echo x > file.txt`,
		`echo x >> file.txt`,
		`echo $(whoami)`,
		"echo `id`",
		`ls &`,
		`git branch -D feature`,
		`git tag v1.0.0`,
		`git remote add origin https://example.com/a.git`,
		`git push origin main`,
		`git -c core.pager=sh log`,
		`FOO=bar ls`,
		`./custom-script.sh`,
		`sudo ls`,
		`sh -c 'ls'`,
		`grep foo bar.txt; rm -rf tmp`,
		`node -e 'console.log(1)'`,
	}
	for _, cmd := range denied {
		if IsWeakCommand(cmd) {
			t.Fatalf("expected command NOT weak: %q", cmd)
		}
	}
}
