package downloadmirror

import (
	"slices"
	"testing"
)

func TestCandidatesOfficialReposAndReverseMapping(t *testing.T) {
	t.Setenv(BaseURLEnv, "")

	cases := []struct {
		name       string
		input      string
		wantMirror string
		wantOrigin string
	}{
		{
			name:       "app latest manifest",
			input:      "https://github.com/nomi-agents/nomi/releases/latest/download/latest-go.json",
			wantMirror: "https://download.withnomi.app/github/nomi-agents/nomi/releases/latest/download/latest-go.json",
			wantOrigin: "https://github.com/nomi-agents/nomi/releases/latest/download/latest-go.json",
		},
		{
			name:       "app release asset with encoded space",
			input:      "https://github.com/nomi-agents/nomi/releases/download/v2.6.16/Nomi%20Setup.exe?v=1",
			wantMirror: "https://download.withnomi.app/github/nomi-agents/nomi/releases/download/v2.6.16/Nomi%20Setup.exe?v=1",
			wantOrigin: "https://github.com/nomi-agents/nomi/releases/download/v2.6.16/Nomi%20Setup.exe?v=1",
		},
		{
			name:       "characters catalog from mirror input",
			input:      "https://download.withnomi.app/github/nomi-agents/nomi-characters/releases/download/catalog/catalog.json",
			wantMirror: "https://download.withnomi.app/github/nomi-agents/nomi-characters/releases/download/catalog/catalog.json",
			wantOrigin: "https://github.com/nomi-agents/nomi-characters/releases/download/catalog/catalog.json",
		},
		{
			name:       "themes release zip",
			input:      "https://github.com/nomi-agents/nomi-themes/releases/download/v1.0.0/theme.nomiplugin",
			wantMirror: "https://download.withnomi.app/github/nomi-agents/nomi-themes/releases/download/v1.0.0/theme.nomiplugin",
			wantOrigin: "https://github.com/nomi-agents/nomi-themes/releases/download/v1.0.0/theme.nomiplugin",
		},
		{
			name:       "workbench preview",
			input:      "https://github.com/nomi-agents/nomi-workbench/releases/download/catalog/nomi.studio.canvas-preview.webp",
			wantMirror: "https://download.withnomi.app/github/nomi-agents/nomi-workbench/releases/download/catalog/nomi.studio.canvas-preview.webp",
			wantOrigin: "https://github.com/nomi-agents/nomi-workbench/releases/download/catalog/nomi.studio.canvas-preview.webp",
		},
		{
			name:       "provider plugin raw file",
			input:      "https://raw.githubusercontent.com/nomi-agents/nomi-plugins/0123456789abcdef0123456789abcdef01234567/plugins/demo/nomi-plugin.json",
			wantMirror: "https://download.withnomi.app/raw/nomi-agents/nomi-plugins/0123456789abcdef0123456789abcdef01234567/plugins/demo/nomi-plugin.json",
			wantOrigin: "https://raw.githubusercontent.com/nomi-agents/nomi-plugins/0123456789abcdef0123456789abcdef01234567/plugins/demo/nomi-plugin.json",
		},
		{
			name:       "codeload zip",
			input:      "https://codeload.github.com/nomi-agents/nomi-workbench/zip/main",
			wantMirror: "https://download.withnomi.app/codeload/nomi-agents/nomi-workbench/zip/main",
			wantOrigin: "https://codeload.github.com/nomi-agents/nomi-workbench/zip/main",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Candidates(tc.input)
			want := []string{tc.wantMirror, tc.wantOrigin}
			if !slices.Equal(got, want) {
				t.Fatalf("Candidates(%q) = %v, want %v", tc.input, got, want)
			}
			if p := PreferredURL(tc.input); p != tc.wantMirror {
				t.Fatalf("PreferredURL(%q) = %q, want %q", tc.input, p, tc.wantMirror)
			}
			if o := CanonicalOriginURL(tc.input); o != tc.wantOrigin {
				t.Fatalf("CanonicalOriginURL(%q) = %q, want %q", tc.input, o, tc.wantOrigin)
			}
			if o2 := CanonicalOriginURL(tc.wantMirror); o2 != tc.wantOrigin {
				t.Fatalf("CanonicalOriginURL(mirror) = %q, want %q", o2, tc.wantOrigin)
			}
			if !IsOfficialAssetURL(tc.input) {
				t.Fatalf("expected IsOfficialAssetURL(%q) = true", tc.input)
			}
		})
	}
}

func TestNonOfficialAndUnsafeURLsStayUntouched(t *testing.T) {
	t.Setenv(BaseURLEnv, "")

	unchanged := []string{
		"https://huggingface.co/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf",
		"https://github.com/ggml-org/llama.cpp/releases/download/b11565/llama.tar.gz",
		"https://github.com/nomi-agents/other-repo/releases/download/v1/a.zip",
		"https://github.com/nomi-agents/nomi/releases/tag/v2.6.16",
		"https://github.com/nomi-agents/nomi/releases/download/v2.6.16/../secret",
		"https://github.com/nomi-agents/nomi/releases/download/v2.6.16/%2e%2e/secret",
		"https://raw.githubusercontent.com/acme/demo/0123456789abcdef0123456789abcdef01234567/nomi-plugin.json",
		"http://127.0.0.1:8080/catalog.json",
		"https://codeload.github.com/acme/demo/zip/HEAD",
		"https://github.com/nomi-agents/nomi/releases/download/v2.6.16/a\\b.zip",
	}
	for _, raw := range unchanged {
		got := Candidates(raw)
		if !slices.Equal(got, []string{raw}) {
			t.Fatalf("Candidates(%q) = %v, want untouched", raw, got)
		}
		if IsOfficialAssetURL(raw) {
			t.Fatalf("IsOfficialAssetURL(%q) should be false", raw)
		}
		if c := CanonicalOriginURL(raw); c != raw {
			t.Fatalf("CanonicalOriginURL(%q) = %q, want %q", raw, c, raw)
		}
	}
}

func TestEnvDisableAndCustomBaseURL(t *testing.T) {
	raw := "https://github.com/nomi-agents/nomi/releases/latest/download/latest-go.json"
	mirror := "https://download.withnomi.app/github/nomi-agents/nomi/releases/latest/download/latest-go.json"

	for _, off := range []string{"off", "OFF", "none", "disabled", "0", "false"} {
		t.Setenv(BaseURLEnv, off)
		if got := Candidates(raw); !slices.Equal(got, []string{raw}) {
			t.Fatalf("env=%q: Candidates = %v, want [%s]", off, got, raw)
		}
		if got := Candidates(mirror); !slices.Equal(got, []string{raw}) {
			t.Fatalf("env=%q: Candidates(mirror) = %v, want [%s]", off, got, raw)
		}
	}

	// Custom HTTPS mirror
	t.Setenv(BaseURLEnv, "https://edge.example.com/proxy/")
	wantCustom := "https://edge.example.com/proxy/github/nomi-agents/nomi/releases/latest/download/latest-go.json"
	if got := Candidates(mirror); !slices.Equal(got, []string{wantCustom, raw}) {
		t.Fatalf("custom mirror Candidates = %v, want [%s %s]", got, wantCustom, raw)
	}
	if got := CanonicalOriginURL(wantCustom); got != raw {
		t.Fatalf("CanonicalOriginURL(custom) = %q, want %q", got, raw)
	}

	// Custom loopback HTTP mirror (used in tests)
	t.Setenv(BaseURLEnv, "http://127.0.0.1:9999")
	wantLoop := "http://127.0.0.1:9999/github/nomi-agents/nomi/releases/latest/download/latest-go.json"
	if got := PreferredURL(raw); got != wantLoop {
		t.Fatalf("loopback mirror PreferredURL = %q, want %q", got, wantLoop)
	}

	// Invalid mirror falls back to DefaultBaseURL
	t.Setenv(BaseURLEnv, "http://insecure.example.com")
	if got := PreferredURL(raw); got != mirror {
		t.Fatalf("invalid mirror PreferredURL = %q, want default %q", got, mirror)
	}
}

func TestCandidatesWithExtraDeduplicates(t *testing.T) {
	t.Setenv(BaseURLEnv, "")
	primary := "https://download.withnomi.app/github/nomi-agents/nomi/releases/download/v2.6.16/Nomi.dmg"
	origin := "https://github.com/nomi-agents/nomi/releases/download/v2.6.16/Nomi.dmg"
	extra := "https://backup.example.com/Nomi.dmg"

	got := CandidatesWithExtra(primary, "", origin, extra, primary)
	want := []string{primary, origin, extra}
	if !slices.Equal(got, want) {
		t.Fatalf("CandidatesWithExtra = %v, want %v", got, want)
	}
}
