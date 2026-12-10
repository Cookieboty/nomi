package extensions

type Live struct {
	Status           string     `json:"status"`
	Error            string     `json:"error,omitempty"`
	Tools            []LiveTool `json:"tools"`
	At               int64      `json:"at,omitempty"`
	Auth             string     `json:"auth,omitempty"`
	HasAuthorization bool       `json:"hasAuthorization,omitempty"`
}

type LiveTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	ReadOnly    bool   `json:"readOnly"`
	Dangerous   bool   `json:"dangerous"`
}

type SkillInfo struct {
	SkillMeta
	Enabled bool     `json:"enabled"`
	Builtin bool     `json:"builtin"`
	Files   []string `json:"files"`
	Dir     string   `json:"dir"`
	Error   string   `json:"error,omitempty"`
}

type MigrateChoice struct {
	Key    string `json:"key"`
	Action string `json:"action,omitempty"`
}

type MigrateImported struct {
	Key  string `json:"key"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type MigrateSkipped struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type MigrateFailed struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Error string `json:"error"`
}

type MigrateResult struct {
	Imported []MigrateImported `json:"imported"`
	Skipped  []MigrateSkipped  `json:"skipped"`
	Failed   []MigrateFailed   `json:"failed"`
}

var toolLabel = map[string]string{"claude": "Claude Code", "codex": "Codex"}

const maxRead = 64 * 1024

type builtinSkill struct {
	meta SkillMeta
	body string
}

var builtinSkills = []builtinSkill{
	{SkillMeta{Name: "weekly-report", Description: "electron.common.use-when-the-user-wants-a-weekly-report", Version: "1.0", License: "MIT", Author: "Nomi"}, "electron.common.weekly-report-helper-1-first-find-out-or"},
	{SkillMeta{Name: "meeting-notes", Description: "electron.common.use-when-the-user-pastes-meeting-notes-a", Version: "1.0", License: "MIT", Author: "Nomi"}, "electron.common.meeting-minutes-output-three-parts-decisions-action-items"},
}

var builtinFiles = map[string][][2]string{
	"meeting-notes": {{"template.md", "electron.common.decisions-action-items-item-owner-due-date-open"}},
}
