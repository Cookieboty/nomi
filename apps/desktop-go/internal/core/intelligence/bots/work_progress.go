package bots

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
)

// WorkProgress is private to one run/node. Browser DOM, form values, cookies
// and tool arguments are never part of the execution journal. VerifyURL is a
// sanitized public entry point used to recreate a browser page after a
// process restart. It must never contain a credential or session token.
type WorkProgress struct {
	Plan              []string              `json:"plan,omitempty"`
	Completed         int                   `json:"completed,omitempty"`
	Receipts          map[string]string     `json:"receipts,omitempty"`
	Reopen            bool                  `json:"reopen,omitempty"`
	VerifyTab         string                `json:"verifyTab,omitempty"`
	VerifyURL         string                `json:"verifyUrl,omitempty"`
	VerifyBrowser     bool                  `json:"verifyBrowser,omitempty"`
	VerifyApp         string                `json:"verifyApp,omitempty"`
	VerifyDesktop     bool                  `json:"verifyDesktop,omitempty"`
	Operation         string                `json:"operation,omitempty"`
	Pending           string                `json:"pending,omitempty"`
	Site              string                `json:"site,omitempty"`
	Question          string                `json:"question,omitempty"`
	Feedback          string                `json:"feedback,omitempty"`
	Answer            string                `json:"answer,omitempty"`
	LockedProjects    []string              `json:"lockedProjects,omitempty"`
	ProjectTxs        []ProjectWorktreeTx   `json:"projectTxs,omitempty"`
	AggregateStatus   string                `json:"aggregateStatus,omitempty"`
	DelegatedSessions []DelegatedSessionRef `json:"delegatedSessions,omitempty"`
	ReviewSummary     string                `json:"reviewSummary,omitempty"`
	DraftReply        string                `json:"draftReply,omitempty"`
	RetryAttempts     int                   `json:"retryAttempts,omitempty"`
}

// SafePublicEntryURL keeps only a public HTTP(S) entry point suitable for
// durable recovery. Query parameters whose names commonly carry credentials,
// session state or one-time tokens are discarded. Fragments and URL userinfo
// are always discarded because neither is needed to reopen the page safely.
func SafePublicEntryURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" || u.User != nil {
		return ""
	}
	u.Scheme = scheme
	hostname := strings.ToLower(u.Hostname())
	if hostname == "" || gwnet.IsPrivateHost(hostname) {
		return ""
	}
	host := hostname
	if port := u.Port(); port != "" {
		host += ":" + port
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	u.Host = host
	u.Fragment = ""
	u.RawFragment = ""
	u.RawQuery = safePublicQuery(u.Query())
	return u.String()
}

func safePublicQuery(q url.Values) string {
	for key := range q {
		if sensitiveURLKey(key) {
			delete(q, key)
		}
	}
	return q.Encode()
}

func sensitiveURLKey(key string) bool {
	key = strings.ToLower(strings.TrimSpace(key))
	if key == "" {
		return false
	}
	for _, marker := range []string{
		"token", "auth", "password", "passwd", "secret", "session", "ticket", "code", "key", "credential", "signature", "sig",
	} {
		if strings.Contains(key, marker) {
			return true
		}
	}
	return false
}

type leaseKey struct{}
type decisionKey struct{}

func StepLease(ctx context.Context) string {
	owner, _ := ctx.Value(leaseKey{}).(string)
	return owner
}

func StepDecision(ctx context.Context) *HITLResolution {
	r, _ := ctx.Value(decisionKey{}).(*HITLResolution)
	return r
}

func (s *Store) LoadProgress(run, node string) (WorkProgress, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var buf string
	p := WorkProgress{Receipts: map[string]string{}}
	err := s.db.QueryRow(`SELECT state FROM bot_work_progress WHERE run_id=? AND node_id=?`, run, node).Scan(&buf)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	err = json.Unmarshal([]byte(buf), &p)
	if p.VerifyURL != "" {
		p.VerifyURL = SafePublicEntryURL(p.VerifyURL)
	}
	if p.Receipts == nil {
		p.Receipts = map[string]string{}
	}
	return p, err
}

func (s *Store) SaveProgress(run, node, owner string, p WorkProgress) error {
	if p.VerifyURL != "" {
		p.VerifyURL = SafePublicEntryURL(p.VerifyURL)
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if len(data) > 65536 {
		return ErrValidation
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	result, err := s.db.Exec(`INSERT INTO bot_work_progress(run_id,node_id,state) SELECT id,?,? FROM bot_runs WHERE id=? AND status=? AND lease_owner=? ON CONFLICT(run_id,node_id) DO UPDATE SET state=excluded.state`, node, string(data), run, RunRunning, owner)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrLeaseLost
	}
	return nil
}
