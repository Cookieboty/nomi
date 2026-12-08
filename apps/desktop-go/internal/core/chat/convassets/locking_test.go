package convassets

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

func TestDistinctInstancesDoNotLoseReferences(t *testing.T) {
	root := t.TempDir()
	first, second := New(root), New(root)
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s := first
			if i%2 == 0 {
				s = second
			}
			if _, e := s.Import("c", fmt.Sprint(i), fmt.Sprintf("%d.txt", i), "upload", []byte(fmt.Sprint(i))); e != nil {
				t.Error(e)
			}
		}(i)
	}
	wg.Wait()
	refs, e := New(root).List("c")
	if e != nil || len(refs) != 30 {
		t.Fatal("lost cross-instance references", len(refs), e)
	}
	if _, e = first.Delete("c"); e != nil {
		t.Fatal(e)
	}
	if _, e = second.Import("c", "late", "late.txt", "upload", []byte("late")); e != ErrDeleted {
		t.Fatal("stale instance revived a deleted conversation", e)
	}
}

func TestAttachmentProcessHelper(t *testing.T) {
	if os.Getenv("NOMI_ATTACHMENT_TEST_HELPER") != "1" {
		return
	}
	root, id := os.Getenv("NOMI_ATTACHMENT_TEST_ROOT"), os.Getenv("NOMI_ATTACHMENT_TEST_ID")
	if _, e := New(root).Import("c", id, id+".txt", "upload", []byte(id)); e != nil {
		t.Fatal(e)
	}
}
func TestConcurrentProcessesPreserveOwnership(t *testing.T) {
	root := t.TempDir()
	cmds := make([]*exec.Cmd, 4)
	for i := range cmds {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAttachmentProcessHelper$")
		cmd.Env = append(os.Environ(), "NOMI_ATTACHMENT_TEST_HELPER=1", "NOMI_ATTACHMENT_TEST_ROOT="+root, fmt.Sprintf("NOMI_ATTACHMENT_TEST_ID=p%d", i))
		if e := cmd.Start(); e != nil {
			t.Fatal(e)
		}
		cmds[i] = cmd
	}
	for _, cmd := range cmds {
		if e := cmd.Wait(); e != nil {
			t.Fatal(e)
		}
	}
	refs, e := New(root).List("c")
	if e != nil || len(refs) != len(cmds) {
		t.Fatal("lost cross-process references", len(refs), e)
	}
}
func TestInvalidAuthorityNeverResetsToEmpty(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	// A target directory cannot be atomically replaced by an index file.
	if e := os.MkdirAll(filepath.Join(s.root, "index.json"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Import("c", "m", "a.txt", "upload", []byte("x")); e == nil {
		t.Fatal("silently overwrote an invalid authority")
	}
	if _, e := s.List("c"); e == nil {
		t.Fatal("invalid index was reset to empty")
	}
}
