package mobilecp

import (
	"runtime"
	"strings"
	"testing"
)

func TestCleanHostnameSuffix(t *testing.T) {
	cases := map[string]string{
		"MacBook-cookie-4.local": "MacBook-cookie-4",
		"studio.localdomain":     "studio",
		"DESKTOP-8A3F2Q":         "DESKTOP-8A3F2Q",
		"studio.":                "studio",
		"  padded  ":             "padded",
		".local":                 ".local", // 只有后缀不算名字，原样留着
	}
	for in, want := range cases {
		if got := cleanHostnameSuffix(in); got != want {
			t.Errorf("cleanHostnameSuffix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestComputerNameIsDisplayName(t *testing.T) {
	name := ComputerName()
	if name == "" {
		t.Fatal("ComputerName() 不应为空：最差也要退回 hostname")
	}
	if strings.HasSuffix(strings.ToLower(name), ".local") {
		t.Fatalf("ComputerName() = %q：不该带 .local 后缀", name)
	}
	if runtime.GOOS == "darwin" {
		// macOS 上优先系统「电脑名称」（scutil --get ComputerName），不是内核 hostname
		if want := scutilComputerName(); want != "" && name != want {
			t.Fatalf("ComputerName() = %q，应为系统电脑名称 %q", name, want)
		}
	}
}
