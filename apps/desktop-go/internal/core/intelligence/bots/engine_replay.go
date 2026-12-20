package bots

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// ReplayFromStepPrepare validates and creates a new Run copying upstream completed checkpoints before execution.
func (e *Engine) ReplayFromStepPrepare(runID, fromNodeID string) (BotSpec, BotRun, error) {
	origRun, err := e.d.Store.GetRun(runID)
	if err != nil {
		return BotSpec{}, BotRun{}, err
	}
	bot, err := e.d.Store.GetBot(origRun.BotID)
	if err != nil {
		return BotSpec{}, BotRun{}, err
	}
	if !bot.Enabled {
		return BotSpec{}, BotRun{}, fmt.Errorf("%w: bot %s is disabled", ErrDisabled, bot.ID)
	}
	effectivePlaybook := bot.Playbook
	snap := &PlaybookSnapshot{
		Runtime:      bot.Runtime,
		Playbook:     bot.Playbook,
		Capabilities: bot.Capabilities,
		Budget:       bot.Budget,
	}
	if origRun.PlaybookSnapshot != nil {
		effectivePlaybook = origRun.PlaybookSnapshot.Playbook
		snap = origRun.PlaybookSnapshot
	}

	adj := make(map[string][]string, len(effectivePlaybook.Nodes))
	nodeExists := false
	for _, n := range effectivePlaybook.Nodes {
		if n.ID == fromNodeID {
			nodeExists = true
		}
	}
	if !nodeExists {
		return BotSpec{}, BotRun{}, fmt.Errorf("%w: node %q not found in playbook", ErrValidation, fromNodeID)
	}
	for _, ed := range effectivePlaybook.Edges {
		adj[ed.Source] = append(adj[ed.Source], ed.Target)
	}

	resetSet := map[string]bool{fromNodeID: true}
	queue := []string{fromNodeID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, nxt := range adj[cur] {
			if !resetSet[nxt] {
				resetSet[nxt] = true
				queue = append(queue, nxt)
			}
		}
	}

	newRun, err := e.d.Store.CreateRun(BotRun{
		ID:                  uuid.NewString(),
		BotID:               bot.ID,
		Status:              RunQueued,
		TriggerKind:         origRun.TriggerKind,
		TriggerPayload:      origRun.TriggerPayload,
		CausationID:         nonEmpty(origRun.CausationID, origRun.ID),
		CorrelationID:       nonEmpty(origRun.CorrelationID, origRun.ID),
		HopCount:            origRun.HopCount,
		TaintedFromExternal: origRun.TaintedFromExternal,
		PlaybookSnapshot:    snap,
	})
	if err != nil {
		return BotSpec{}, BotRun{}, err
	}

	origCPs, err := e.d.Store.ListCheckpoints(origRun.ID)
	if err != nil {
		return BotSpec{}, BotRun{}, err
	}
	for _, cp := range origCPs {
		if resetSet[cp.NodeID] {
			continue
		}
		if cp.Status == StepCompleted || cp.Status == StepSkipped {
			cp.RunID = newRun.ID
			if err := e.d.Store.UpsertCheckpoint(cp); err != nil {
				return BotSpec{}, BotRun{}, err
			}
		}
	}
	return bot, newRun, nil
}

// ReplayFromStep creates a new Run copying upstream completed checkpoints and re-executing from fromNodeID onward.
func (e *Engine) ReplayFromStep(ctx context.Context, runID, fromNodeID string) (BotRun, error) {
	bot, newRun, err := e.ReplayFromStepPrepare(runID, fromNodeID)
	if err != nil {
		return BotRun{}, err
	}
	return e.Execute(ctx, bot, newRun)
}
