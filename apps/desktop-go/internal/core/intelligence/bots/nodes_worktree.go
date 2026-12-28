package bots

import (
	"fmt"
	"path/filepath"
	"strings"
)

// WorktreeHandle describes an isolated Git worktree created for one workflow agent step.
type WorktreeHandle struct {
	Path   string
	Branch string
	Repo   string
}

// WorktreeSummary reports changed files and bounded diff output produced inside an isolated worktree.
type WorktreeSummary struct {
	WorktreePath string   `json:"worktreePath"`
	Branch       string   `json:"branch"`
	ChangedFiles []string `json:"changedFiles"`
	DiffStat     string   `json:"diffStat"`
	DiffPreview  string   `json:"diffPreview"`
}

// WorktreeIsolator creates, inspects, and cleans up per-step Git worktrees.
type WorktreeIsolator interface {
	Create(runID, nodeID, repoDir string) (WorktreeHandle, error)
	Inspect(handle WorktreeHandle) (WorktreeSummary, error)
	Cleanup(handle WorktreeHandle) error
}

func configStringSlice(cfg map[string]any, key string) []string {
	if cfg == nil {
		return nil
	}
	raw, ok := cfg[key]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		out := make([]string, 0, len(v))
		for _, s := range v {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				if t := strings.TrimSpace(s); t != "" {
					out = append(out, t)
				}
			}
		}
		return out
	case string:
		if t := strings.TrimSpace(v); t != "" {
			return []string{t}
		}
	}
	return nil
}

// narrowNodeAllowedPaths resolves step-level allowedPaths relative to baseDir and strictly
// verifies that every narrowed entry stays inside the parent authorized allowedPaths.
func narrowNodeAllowedPaths(baseDir string, parentAllowed, nodeDeclared []string) ([]string, []string, error) {
	if len(nodeDeclared) == 0 {
		return parentAllowed, nil, nil
	}
	narrowed := make([]string, 0, len(nodeDeclared))
	relPatterns := make([]string, 0, len(nodeDeclared))
	for _, raw := range nodeDeclared {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		clean := filepath.Clean(entry)
		if strings.ContainsRune(clean, '\x00') || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return nil, nil, fmt.Errorf("%w: node allowedPaths %q escapes workspace", ErrActionDenied, raw)
		}
		candidate := clean
		rel := filepath.ToSlash(clean)
		if !filepath.IsAbs(clean) {
			if strings.TrimSpace(baseDir) == "" {
				return nil, nil, fmt.Errorf("%w: relative allowedPaths %q requires workspace root", ErrActionDenied, raw)
			}
			candidate = filepath.Join(baseDir, clean)
		} else if baseDir != "" {
			if r, err := filepath.Rel(baseDir, clean); err == nil {
				rel = filepath.ToSlash(r)
			}
		}
		if len(parentAllowed) > 0 && !isPathWithinAllowed(candidate, parentAllowed) {
			return nil, nil, fmt.Errorf("%w: node allowedPaths %q exceeds project authorization", ErrActionDenied, raw)
		}
		narrowed = append(narrowed, candidate)
		relPatterns = append(relPatterns, strings.TrimSuffix(rel, "/"))
	}
	return narrowed, relPatterns, nil
}

func checkChangedFilesWithin(changedFiles, relAllowed []string) error {
	if len(relAllowed) == 0 || len(changedFiles) == 0 {
		return nil
	}
	for _, file := range changedFiles {
		normFile := filepath.ToSlash(filepath.Clean(file))
		ok := false
		for _, allow := range relAllowed {
			normAllow := strings.TrimPrefix(strings.TrimSuffix(filepath.ToSlash(filepath.Clean(allow)), "/**"), "./")
			normAllow = strings.TrimSuffix(normAllow, "/*")
			normAllow = strings.TrimSuffix(normAllow, "/")
			if normAllow == "" || normAllow == "." {
				ok = true
				break
			}
			if normFile == normAllow || strings.HasPrefix(normFile, normAllow+"/") {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("%w: modified file %q outside step allowed_paths %v", ErrActionDenied, normFile, relAllowed)
		}
	}
	return nil
}

// buildReviewOfContext gathers summaries and worktree diffs from upstream steps listed in reviewOf.
func buildReviewOfContext(stepIDs []string, env map[string]any) string {
	if len(stepIDs) == 0 || env == nil {
		return ""
	}
	stepsMap, ok := env["steps"].(map[string]any)
	if !ok {
		return ""
	}
	var sb strings.Builder
	for _, rawID := range stepIDs {
		sid := strings.TrimSpace(rawID)
		if sid == "" {
			continue
		}
		st, ok := stepsMap[sid].(map[string]any)
		if !ok {
			continue
		}
		out, _ := st["output"].(map[string]any)
		if out == nil {
			continue
		}
		sb.WriteString(fmt.Sprintf("\n\n### Cross-Review Target: `%s`\n", sid))
		if sum, _ := out["summary"].(string); strings.TrimSpace(sum) != "" {
			sb.WriteString("**Summary:**\n")
			sb.WriteString(strings.TrimSpace(sum))
			sb.WriteString("\n")
		}
		if wt, ok := out["worktree"].(map[string]any); ok {
			if branch, _ := wt["branch"].(string); branch != "" {
				sb.WriteString(fmt.Sprintf("**Branch:** `%s`\n", branch))
			}
			if stat, _ := wt["diffStat"].(string); strings.TrimSpace(stat) != "" {
				sb.WriteString("**Diff stat:**\n```\n" + strings.TrimSpace(stat) + "\n```\n")
			}
			if diff, _ := wt["diffPreview"].(string); strings.TrimSpace(diff) != "" {
				sb.WriteString("**Diff preview:**\n```diff\n" + strings.TrimSpace(diff) + "\n```\n")
			}
		}
	}
	return sb.String()
}
