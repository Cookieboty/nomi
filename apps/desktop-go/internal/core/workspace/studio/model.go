// Package studio implements Nomi's domain-agnostic spatial artifact microkernel
// backing infinite UI canvases, slide decks, and multi-artifact orchestration plugins.
package studio

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
)

var (
	ErrNotFound = errors.New("studio: not found")
	ErrConflict = errors.New("studio: revision conflict")
	ErrBadInput = errors.New("studio: bad input")
	ErrEscape   = errors.New("studio: path escape rejected")
)

var safeIDRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$`)

func IsValidID(id string) bool {
	return safeIDRe.MatchString(id)
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(b[:]))
}

func hashContent(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:16])
}

type StudioLayout struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	W      float64 `json:"w"`
	H      float64 `json:"h"`
	Order  int     `json:"order"`
	ZIndex int     `json:"zIndex"`
}

type StudioProvenance struct {
	SessionID          string   `json:"sessionId,omitempty"`
	MessageID          string   `json:"messageId,omitempty"`
	BotRunID           string   `json:"botRunId,omitempty"`
	DerivedFromItemIDs []string `json:"derivedFromItemIds,omitempty"`
	Tainted            bool     `json:"tainted,omitempty"`
}

type StudioPage struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Order int    `json:"order"`
}

type StudioItem struct {
	ID           string            `json:"id"`
	PageID       string            `json:"pageId"`
	Title        string            `json:"title"`
	Group        string            `json:"group,omitempty"`
	Variant      string            `json:"variant,omitempty"`
	Layout       StudioLayout      `json:"layout"`
	ContentType  string            `json:"contentType"`
	PayloadRef   string            `json:"payloadRef"`
	ThumbnailRef string            `json:"thumbnailRef,omitempty"`
	CurrentHash  string            `json:"currentHash"`
	BaselineHash string            `json:"baselineHash"`
	Changed      bool              `json:"changed"`
	Provenance   *StudioProvenance `json:"provenance,omitempty"`
	Meta         map[string]any    `json:"meta,omitempty"`
	UpdatedAt    int64             `json:"updatedAt"`
}

type StudioAnnotationAnchor struct {
	XPct        float64 `json:"xPct"`
	YPct        float64 `json:"yPct"`
	Selector    string  `json:"selector,omitempty"`
	ElementText string  `json:"elementText,omitempty"`
}

type StudioAnnotationReply struct {
	ID        string `json:"id"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"createdAt"`
}

type StudioAnnotation struct {
	ID                string                  `json:"id"`
	ItemID            string                  `json:"itemId"`
	Author            string                  `json:"author"`
	Anchor            *StudioAnnotationAnchor `json:"anchor,omitempty"`
	Body              string                  `json:"body"`
	Status            string                  `json:"status"`
	Replies           []StudioAnnotationReply `json:"replies"`
	ResolvedByRunID   string                  `json:"resolvedByRunId,omitempty"`
	ResolutionSummary string                  `json:"resolutionSummary,omitempty"`
	CreatedAt         int64                   `json:"createdAt"`
	UpdatedAt         int64                   `json:"updatedAt"`
}

type StudioEdge struct {
	ID         string `json:"id"`
	FromItemID string `json:"fromItemId"`
	ToItemID   string `json:"toItemId"`
	Kind       string `json:"kind"`
	Label      string `json:"label,omitempty"`
}

type StudioDocument struct {
	ID           string                `json:"id"`
	StudioType   string                `json:"studioType"`
	Title        string                `json:"title"`
	ProjectID    string                `json:"projectId,omitempty"`
	SessionID    string                `json:"sessionId,omitempty"`
	ThemePreset  string                `json:"themePreset,omitempty"`
	Pages        []StudioPage          `json:"pages"`
	Items        map[string]StudioItem `json:"items"`
	Edges        []StudioEdge          `json:"edges"`
	Annotations  []StudioAnnotation    `json:"annotations"`
	HeadRevision int                   `json:"headRevision"`
	CreatedAt    int64                 `json:"createdAt"`
	UpdatedAt    int64                 `json:"updatedAt"`
}

type StudioDocView struct {
	Document StudioDocument    `json:"document"`
	Payloads map[string]string `json:"payloads,omitempty"`
}

type StudioDocIndexEntry struct {
	ID           string `json:"id"`
	StudioType   string `json:"studioType"`
	Title        string `json:"title"`
	ProjectID    string `json:"projectId,omitempty"`
	SessionID    string `json:"sessionId,omitempty"`
	StorageDir   string `json:"-"`
	PageCount    int    `json:"pageCount"`
	ItemCount    int    `json:"itemCount"`
	ChangedCount int    `json:"changedCount"`
	OpenComments int    `json:"openComments"`
	HeadRevision int    `json:"headRevision"`
	UpdatedAt    int64  `json:"updatedAt"`
}

type StudioRevision struct {
	Revision        int                   `json:"revision"`
	Author          string                `json:"author"`
	Summary         string                `json:"summary"`
	Timestamp       int64                 `json:"timestamp"`
	AffectedItemIDs []string              `json:"affectedItemIds"`
	ItemSnapshots   map[string]StudioItem `json:"itemSnapshots,omitempty"`
	PagesSnapshot   []StudioPage          `json:"pagesSnapshot,omitempty"`
	EdgesSnapshot   []StudioEdge          `json:"edgesSnapshot,omitempty"`
}

type RevisionDiffItem struct {
	ItemID           string `json:"itemId"`
	Title            string `json:"title"`
	CurrentHash      string `json:"currentHash"`
	BaselineHash     string `json:"baselineHash"`
	RevisionHash     string `json:"revisionHash,omitempty"`
	Changed          bool   `json:"changed"`
	ExistsInRevision bool   `json:"existsInRevision"`
}

type RevisionDiffView struct {
	DocID        string             `json:"docId"`
	Revision     int                `json:"revision"`
	HeadRevision int                `json:"headRevision"`
	Summary      string             `json:"summary"`
	Timestamp    int64              `json:"timestamp"`
	Items        []RevisionDiffItem `json:"items"`
}

type OutlineItemEntry struct {
	ID           string       `json:"id"`
	PageID       string       `json:"pageId"`
	Title        string       `json:"title"`
	Group        string       `json:"group,omitempty"`
	Variant      string       `json:"variant,omitempty"`
	Layout       StudioLayout `json:"layout"`
	ContentType  string       `json:"contentType"`
	Changed      bool         `json:"changed"`
	OpenComments int          `json:"openComments"`
	ThumbnailRef string       `json:"thumbnailRef,omitempty"`
}

type OutlinePageEntry struct {
	ID    string             `json:"id"`
	Title string             `json:"title"`
	Order int                `json:"order"`
	Items []OutlineItemEntry `json:"items"`
}

type OutlineView struct {
	DocID        string             `json:"docId"`
	StudioType   string             `json:"studioType"`
	Title        string             `json:"title"`
	HeadRevision int                `json:"headRevision"`
	TotalItems   int                `json:"totalItems"`
	ChangedCount int                `json:"changedCount"`
	OpenComments int                `json:"openComments"`
	Pages        []OutlinePageEntry `json:"pages"`
}

type ItemWithPayload struct {
	Item        StudioItem         `json:"item"`
	Payload     string             `json:"payload"`
	Annotations []StudioAnnotation `json:"annotations"`
}

type StudioBucketSummary struct {
	DocCount         int    `json:"docCount"`
	ItemCount        int    `json:"itemCount"`
	ChangedCount     int    `json:"changedCount"`
	OpenComments     int    `json:"openComments"`
	LatestDocID      string `json:"latestDocId,omitempty"`
	LatestStudioType string `json:"latestStudioType,omitempty"`
	LatestTitle      string `json:"latestTitle,omitempty"`
}

type StudioSummary struct {
	ByProject map[string]StudioBucketSummary `json:"byProject"`
	BySession map[string]StudioBucketSummary `json:"bySession"`
	TotalDocs int                            `json:"totalDocs"`
}

type DocChangedEvent struct {
	DocID          string   `json:"docId"`
	StudioType     string   `json:"studioType"`
	ProjectID      string   `json:"projectId,omitempty"`
	SessionID      string   `json:"sessionId,omitempty"`
	Revision       int      `json:"revision"`
	Reason         string   `json:"reason"`
	UpdatedItemIDs []string `json:"updatedItemIds,omitempty"`
}

type HandoffEvent struct {
	SourceDocID      string   `json:"sourceDocId"`
	TargetDocID      string   `json:"targetDocId"`
	TargetStudioType string   `json:"targetStudioType"`
	TargetTitle      string   `json:"targetTitle"`
	ProjectID        string   `json:"projectId,omitempty"`
	SessionID        string   `json:"sessionId,omitempty"`
	CopiedItemIDs    []string `json:"copiedItemIds"`
}

type HandoffResult struct {
	TargetDoc        StudioDocument `json:"targetDoc"`
	SourceDocID      string         `json:"sourceDocId"`
	TargetStudioType string         `json:"targetStudioType"`
	CopiedItemIDs    []string       `json:"copiedItemIds"`
}
