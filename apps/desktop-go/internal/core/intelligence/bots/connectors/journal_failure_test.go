package connectors

import (
	"context"
	"errors"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
)

func TestJournalFailuresDoNotSilentlyReplay(t *testing.T) {
	for _, tc := range []struct {
		name, sql string
		calls     int
	}{
		{"read", `DROP TABLE bot_external_journal`, 0},
		{"intent", `CREATE TRIGGER deny_insert BEFORE INSERT ON bot_external_journal BEGIN SELECT RAISE(FAIL,'unavailable'); END`, 0},
		{"finish", `CREATE TRIGGER deny_update BEFORE UPDATE ON bot_external_journal BEGIN SELECT RAISE(FAIL,'unavailable'); END`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			m, err := NewManager(ManagerDeps{Secrets: fakeSecretBox{}, MCPExecute: func(context.Context, bots.ConnectorRequest) (bots.ConnectorResponse, error) {
				calls++
				return bots.ConnectorResponse{Output: "ok"}, nil
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer m.Stop()
			if _, err := m.Store.db.Exec(tc.sql); err != nil {
				t.Fatal(err)
			}
			req := bots.ConnectorRequest{RunID: "r", NodeID: "n", Action: "mcp.test"}
			for range 2 {
				_, err = m.ExecuteAction(context.Background(), req)
				if err == nil {
					t.Fatal("missing journal error")
				}
			}
			if calls != tc.calls {
				t.Fatalf("external calls=%d want %d", calls, tc.calls)
			}
			var pause *bots.PauseForHITL
			if tc.name == "finish" && !errors.As(err, &pause) {
				t.Fatalf("expected reconciliation, got %v", err)
			}
		})
	}
}
