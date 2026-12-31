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
		`gh pr checks 583 | cut -f1-2; gh pr view 583`,
		`gh release view v2.6.16 --json url,isDraft`,
		`gh run list -L 5`,
		`gh workflow list`,
		`gh auth status`,
		`gh version`,
		`git ls-remote origin HEAD refs/tags/v2.6.16`,
		`git rev-list --left-right --count origin/main...HEAD`,
		`git merge-base HEAD origin/main`,
		`git --version`,
		`sed -n '97,165p' backend/internal/migration/clickhouse.go`,
		`sed -n '1,50p;80,90p' a.go`,
		`uv --version`,
		`docker --version`,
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
		`gh pr merge 583`,
		`gh pr create --title test`,
		`gh pr view 583 -w`,
		`gh auth status --show-token`,
		`sed -i '' 's/a/b/' a.go`,
		`sed -n 's/a/b/p' a.go`,
		`gh api -X POST repos/org/repo/issues`,
		`gh api -f title=hi repos/org/repo/issues`,
		`gh api --field body=x repos/org/repo/issues/1/comments`,
	}
	for _, cmd := range denied {
		if IsWeakCommand(cmd) {
			t.Fatalf("expected command NOT weak: %q", cmd)
		}
	}
}

func TestIsWeakCommandExtendedReadOnly(t *testing.T) {
	allowed := []string{
		`git grep -n 'foo' -- '*.go'`,
		`git --no-pager -C repo status`,
		`git -P --no-optional-locks diff HEAD~1`,
		`GIT_PAGER=cat git log -n 5`,
		`LC_ALL=C sort foo.txt`,
		`gh run watch 12345`,
		`gh api repos/org/repo/actions/runs`,
		`gh api -X GET repos/org/repo/releases`,
		`shasum -a 256 dist.dmg`,
	}
	for _, cmd := range allowed {
		if !IsWeakCommand(cmd) {
			t.Fatalf("expected extended weak command allowed: %q", cmd)
		}
	}
}
