package bots

import (
	"encoding/json"
	"errors"
)

var (
	ErrACLDenied       = errors.New("blackboard ACL denied")
	ErrVersionConflict = errors.New("blackboard entry version conflict")
	ErrLeaseHeld       = errors.New("blackboard lease already held")
	ErrCycleDetected   = errors.New("cross-bot causal cycle detected")
)

// Blackboard ACL and entry kinds.
const (
	BlackboardKindState    = "state"
	BlackboardKindFinding  = "finding"
	BlackboardKindArtifact = "artifact"
	BlackboardKindProposal = "proposal"
)

type BlackboardACL struct {
	Readers []string `json:"readers,omitempty"`
	Writers []string `json:"writers,omitempty"`
}

type Blackboard struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Scope       string          `json:"scope"` // global | project:<id> | team:<id>
	Schema      json.RawMessage `json:"schema,omitempty"`
	ACL         BlackboardACL   `json:"acl"`
	CreatedAt   int64           `json:"createdAt"`
	UpdatedAt   int64           `json:"updatedAt"`
}

type BlackboardEntry struct {
	BoardID     string   `json:"boardId"`
	Key         string   `json:"key"`
	Kind        string   `json:"kind"`
	Value       any      `json:"value,omitempty"`
	Version     int      `json:"version"`
	AuthorBotID string   `json:"authorBotId,omitempty"`
	AuthorRunID string   `json:"authorRunId,omitempty"`
	CausationID string   `json:"causationId,omitempty"`
	HopCount    int      `json:"hopCount"`
	Tainted     bool     `json:"tainted"`
	Tags        []string `json:"tags,omitempty"`
	ExpiresAt   *int64   `json:"expiresAt,omitempty"`
	UpdatedAt   int64    `json:"updatedAt"`
}

type BlackboardRevision struct {
	ID          string `json:"id"`
	BoardID     string `json:"boardId"`
	Key         string `json:"key"`
	PrevVersion int    `json:"prevVersion"`
	NewVersion  int    `json:"newVersion"`
	Value       any    `json:"value,omitempty"`
	AuthorType  string `json:"authorType"` // bot | user
	AuthorID    string `json:"authorId"`
	RunID       string `json:"runId,omitempty"`
	Reason      string `json:"reason,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
}

type BlackboardLease struct {
	BoardID   string `json:"boardId"`
	Key       string `json:"key"`
	BotID     string `json:"botId"`
	RunID     string `json:"runId"`
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
	CreatedAt int64  `json:"createdAt"`
}

type BlackboardEvent struct {
	EventType   string          `json:"eventType"` // created | updated | deleted | expired
	BoardID     string          `json:"boardId"`
	Key         string          `json:"key"`
	Entry       BlackboardEntry `json:"entry"`
	AuthorBotID string          `json:"authorBotId,omitempty"`
	AuthorType  string          `json:"authorType"` // bot | user
	CausationID string          `json:"causationId,omitempty"`
	HopCount    int             `json:"hopCount"`
	Tainted     bool            `json:"tainted"`
}
