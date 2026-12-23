package procbox

import "testing"

func TestBuildWindowsPolicyStrict(t *testing.T) {
	p := BuildWindowsPolicy(Config{Profile: ProfileStrict})

	if p.Profile != ProfileStrict {
		t.Fatalf("profile = %q, want %q", p.Profile, ProfileStrict)
	}
	wantJob := JobLimitKillOnJobClose |
		JobLimitDieOnUnhandledException |
		JobLimitActiveProcess |
		JobLimitJobMemory
	if p.JobLimitFlags != wantJob {
		t.Fatalf("JobLimitFlags = %#x, want %#x", p.JobLimitFlags, wantJob)
	}
	if p.JobLimitFlags&(JobLimitBreakawayOK|JobLimitSilentBreakawayOK) != 0 {
		t.Fatalf("strict policy must never allow breakaway: %#x", p.JobLimitFlags)
	}
	if p.ActiveProcessLimit != defaultStrictMaxProcesses {
		t.Fatalf("ActiveProcessLimit = %d, want %d", p.ActiveProcessLimit, defaultStrictMaxProcesses)
	}
	if p.JobMemoryBytes != defaultStrictMemoryBytes {
		t.Fatalf("JobMemoryBytes = %d, want %d", p.JobMemoryBytes, defaultStrictMemoryBytes)
	}

	wantUI := UILimitHandles |
		UILimitReadClipboard |
		UILimitWriteClipboard |
		UILimitSystemParameters |
		UILimitDisplaySettings |
		UILimitGlobalAtoms |
		UILimitDesktop |
		UILimitExitWindows
	if p.UIRestrictionFlags != wantUI {
		t.Fatalf("UIRestrictionFlags = %#x, want %#x", p.UIRestrictionFlags, wantUI)
	}

	wantToken := TokenDisableMaxPrivilege | TokenLuaToken
	if p.RestrictedTokenFlags != wantToken {
		t.Fatalf("RestrictedTokenFlags = %#x, want %#x", p.RestrictedTokenFlags, wantToken)
	}
	if p.RestrictedTokenFlags&TokenSandboxInert != 0 {
		t.Fatalf("RestrictedTokenFlags must never set SANDBOX_INERT: %#x", p.RestrictedTokenFlags)
	}
}

func TestBuildWindowsPolicyCLI(t *testing.T) {
	p := BuildWindowsPolicy(Config{Profile: ProfileCLI})

	if p.Profile != ProfileCLI {
		t.Fatalf("profile = %q, want %q", p.Profile, ProfileCLI)
	}
	wantJob := JobLimitKillOnJobClose |
		JobLimitDieOnUnhandledException |
		JobLimitActiveProcess
	if p.JobLimitFlags != wantJob {
		t.Fatalf("JobLimitFlags = %#x, want %#x", p.JobLimitFlags, wantJob)
	}
	if p.JobLimitFlags&(JobLimitBreakawayOK|JobLimitSilentBreakawayOK) != 0 {
		t.Fatalf("cli policy must never allow breakaway: %#x", p.JobLimitFlags)
	}
	if p.ActiveProcessLimit != defaultCLIMaxProcesses {
		t.Fatalf("ActiveProcessLimit = %d, want %d", p.ActiveProcessLimit, defaultCLIMaxProcesses)
	}
	if p.JobMemoryBytes != 0 {
		t.Fatalf("JobMemoryBytes = %d, want 0", p.JobMemoryBytes)
	}

	wantUI := UILimitSystemParameters |
		UILimitDisplaySettings |
		UILimitGlobalAtoms |
		UILimitDesktop |
		UILimitExitWindows
	if p.UIRestrictionFlags != wantUI {
		t.Fatalf("UIRestrictionFlags = %#x, want %#x", p.UIRestrictionFlags, wantUI)
	}
	if p.UIRestrictionFlags&(UILimitHandles|UILimitReadClipboard|UILimitWriteClipboard) != 0 {
		t.Fatalf("cli policy must keep handles/clipboard unrestricted: %#x", p.UIRestrictionFlags)
	}

	wantToken := TokenDisableMaxPrivilege | TokenLuaToken
	if p.RestrictedTokenFlags != wantToken {
		t.Fatalf("RestrictedTokenFlags = %#x, want %#x", p.RestrictedTokenFlags, wantToken)
	}
	if p.RestrictedTokenFlags&TokenSandboxInert != 0 {
		t.Fatalf("RestrictedTokenFlags must never set SANDBOX_INERT: %#x", p.RestrictedTokenFlags)
	}
}

func TestBuildWindowsPolicyOverridesAndDefault(t *testing.T) {
	p := BuildWindowsPolicy(Config{
		Profile:        ProfileStrict,
		MaxProcesses:   4,
		JobMemoryBytes: 256 << 20,
	})
	if p.ActiveProcessLimit != 4 || p.JobMemoryBytes != 256<<20 {
		t.Fatalf("custom strict overrides ignored: %+v", p)
	}

	cliWithMem := BuildWindowsPolicy(Config{
		Profile:        ProfileCLI,
		MaxProcesses:   64,
		JobMemoryBytes: 1024 << 20,
	})
	wantProcMem := uintptr((1024 << 20) * 3 / 4)
	if cliWithMem.ActiveProcessLimit != 64 ||
		cliWithMem.JobMemoryBytes != 1024<<20 ||
		cliWithMem.JobLimitFlags&JobLimitJobMemory == 0 ||
		cliWithMem.ProcessMemoryBytes != wantProcMem ||
		cliWithMem.JobLimitFlags&JobLimitProcessMemory == 0 {
		t.Fatalf("cli overrides ignored: %+v", cliWithMem)
	}

	// 空 Profile 应回退到 ProfileStrict（fail-closed）
	def := BuildWindowsPolicy(Config{})
	if def.Profile != ProfileStrict || def.UIRestrictionFlags&UILimitWriteClipboard == 0 {
		t.Fatalf("empty profile should default to strict: %+v", def)
	}
}

func TestComputeCLIMemoryBytes(t *testing.T) {
	cases := []struct {
		name      string
		totalPhys uint64
		env       string
		want      uintptr
	}{
		{"4GB", 4 << 30, "", 3 << 30},
		{"8GB", 8 << 30, "", 4 << 30},
		{"16GB", 16 << 30, "", 8 << 30},
		{"32GB", 32 << 30, "", 16 << 30},
		{"64GB", 64 << 30, "", 16 << 30},
		{"128GB", 128 << 30, "", 16 << 30},
		{"zero_phys", 0, "", 8 << 30},
		{"env_2048", 64 << 30, "2048", 2048 << 20},
		{"env_zero", 64 << 30, "0", 0},
		{"env_unlimited", 64 << 30, " unlimited ", 0},
		{"env_clamp_min", 64 << 30, "100", 512 << 20},
		{"env_clamp_phys", 4 << 30, "16384", 4 << 30},
		{"env_invalid_fallback", 16 << 30, "abc", 8 << 30},
	}
	for _, tc := range cases {
		if got := ComputeCLIMemoryBytes(tc.totalPhys, tc.env); got != tc.want {
			t.Errorf("%s: ComputeCLIMemoryBytes(%d, %q) = %d, want %d", tc.name, tc.totalPhys, tc.env, got, tc.want)
		}
	}
}

func TestComputeTotalCLIMemoryBytes(t *testing.T) {
	cases := []struct {
		name      string
		totalPhys uint64
		env       string
		want      uintptr
	}{
		{"8GB", 8 << 30, "", 4 << 30},
		{"16GB", 16 << 30, "", (16 << 30) * 65 / 100},
		{"32GB", 32 << 30, "", (32 << 30) * 65 / 100},
		{"64GB", 64 << 30, "", (64 << 30) * 65 / 100},
		{"zero_phys", 0, "", 6 << 30},
		{"env_off", 32 << 30, "off", 0},
		{"env_4096", 32 << 30, "4096", 4096 << 20},
		{"env_clamp_phys", 8 << 30, "16384", 8 << 30},
	}
	for _, tc := range cases {
		if got := ComputeTotalCLIMemoryBytes(tc.totalPhys, tc.env); got != tc.want {
			t.Errorf("%s: ComputeTotalCLIMemoryBytes(%d, %q) = %d, want %d", tc.name, tc.totalPhys, tc.env, got, tc.want)
		}
	}
}

func TestBuildLinuxScopeArgs(t *testing.T) {
	args := BuildLinuxScopeArgs("nomi-cli-10-1.scope", Config{
		Profile:        ProfileCLI,
		JobMemoryBytes: 8 << 30,
	}, "/usr/bin/node", []string{"cli.js", "--foo"})
	joined := ""
	for i, a := range args {
		if i > 0 {
			joined += " "
		}
		joined += a
	}
	wantSubstrings := []string{
		"--user --scope --quiet --collect --unit=nomi-cli-10-1.scope",
		"-p OOMPolicy=continue",
		"-p MemoryMax=8589934592",
		"-p MemorySwapMax=2147483648",
		"-p TasksMax=256",
		"-- /usr/bin/node cli.js --foo",
	}
	for _, sub := range wantSubstrings {
		found := false
		for i := 0; i+len(sub) <= len(joined); i++ {
			if joined[i:i+len(sub)] == sub {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("BuildLinuxScopeArgs missing %q in %q", sub, joined)
		}
	}

	strictArgs := BuildLinuxScopeArgs("nomi-strict-10-1.scope", Config{
		Profile:        ProfileStrict,
		MaxProcesses:   4,
		JobMemoryBytes: 136 << 20,
	}, "/usr/bin/worker", nil)
	foundTasks := false
	for i := 0; i+1 < len(strictArgs); i++ {
		if strictArgs[i] == "-p" && strictArgs[i+1] == "TasksMax=64" {
			foundTasks = true
			break
		}
	}
	if !foundTasks {
		t.Errorf("BuildLinuxScopeArgs(strict, MaxProcesses=4) missing -p TasksMax=64 in %v", strictArgs)
	}
}
