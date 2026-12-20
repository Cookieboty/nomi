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
