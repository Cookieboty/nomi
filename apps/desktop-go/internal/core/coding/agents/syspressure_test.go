package agents

import "testing"

func TestLevelFromAvailable(t *testing.T) {
	for avail, want := range map[float64]string{-1: PressureUnknown, 3: PressureCritical, 10: PressureWarn, 50: PressureNormal} {
		if got := levelFromAvailable(avail); got != want {
			t.Errorf("levelFromAvailable(%v) = %s, want %s", avail, got, want)
		}
	}
}

func TestWindowsAvailablePercent(t *testing.T) {
	if got := windowsAvailablePercent(0, 0, 100, 50); got != -1 {
		t.Fatalf("totalPhys=0: got %v, want -1", got)
	}
	if got := windowsAvailablePercent(1000, 500, 2000, 80); got != 4 || levelFromAvailable(got) != PressureCritical {
		t.Fatalf("low commit avail: got %v (%s), want 4 (critical)", got, levelFromAvailable(got))
	}
	if got := windowsAvailablePercent(1000, 500, 2000, 200); got != 10 || levelFromAvailable(got) != PressureWarn {
		t.Fatalf("warn commit avail: got %v (%s), want 10 (warn)", got, levelFromAvailable(got))
	}
	if got := windowsAvailablePercent(1000, 50, 2000, 1200); got != 5 || levelFromAvailable(got) != PressureCritical {
		t.Fatalf("low phys avail: got %v (%s), want 5 (critical)", got, levelFromAvailable(got))
	}
	if got := windowsAvailablePercent(1000, 400, 0, 0); got != 40 || levelFromAvailable(got) != PressureNormal {
		t.Fatalf("totalPageFile=0 fallback: got %v (%s), want 40 (normal)", got, levelFromAvailable(got))
	}
}
