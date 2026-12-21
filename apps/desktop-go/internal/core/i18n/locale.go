// Package i18n：界面语言（LocaleService 持久化部分）与主进程翻译 t()。
package i18n

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type State struct {
	Pref   string `json:"pref"`
	Locale string `json:"locale"`
}

type Service struct {
	file   string
	pref   string
	system []string
	emit   func(State)
}

func New(file string, systemLangs []string, emit func(State)) *Service {
	s := &Service{file: file, pref: "system", system: systemLangs, emit: emit}
	if raw, err := os.ReadFile(file); err == nil {
		var j struct {
			Locale any `json:"locale"`
		}
		if json.Unmarshal(raw, &j) == nil {
			if p, ok := j.Locale.(string); ok && isPref(p) {
				s.pref = p
			}
		}
	}
	return s
}

func isPref(p string) bool {
	return p == "system" || p == "zh-CN" || p == "en"
}

func Resolve(pref string, system []string) string {
	if pref == "zh-CN" || pref == "en" {
		return pref
	}
	for _, l := range system {
		l = strings.ToLower(l)
		if strings.HasPrefix(l, "zh") {
			return "zh-CN"
		}
		if strings.HasPrefix(l, "en") {
			return "en"
		}
	}
	return "zh-CN"
}

func (s *Service) Get() State {
	return State{Pref: s.pref, Locale: Resolve(s.pref, s.system)}
}

func (s *Service) Set(pref any) (State, error) {
	p, _ := pref.(string)
	if !isPref(p) {
		return State{}, fmt.Errorf("unknown locale: %v", pref)
	}
	s.pref = p
	b, _ := json.MarshalIndent(map[string]string{"locale": p}, "", "  ")
	if err := writePrivateFileAtomic(s.file, append(b, '\n')); err != nil {
		return State{}, err
	}
	st := s.Get()
	if s.emit != nil {
		s.emit(st)
	}
	return st, nil
}

// Dict：返回空表
func (s *Service) Dict() map[string]string { return map[string]string{} }

func writePrivateFileAtomic(filePath string, data []byte) error {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, filepath.Base(filePath)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, filePath); err != nil {
		return err
	}
	cleanup = false
	return nil
}
