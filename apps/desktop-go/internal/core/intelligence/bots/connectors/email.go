package connectors

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	gatewaynet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
)

type EmailPreset struct {
	IMAPHost string
	IMAPPort int
	SMTPHost string
	SMTPPort int
}

var EmailPresets = map[string]EmailPreset{
	"gmail":    {IMAPHost: "imap.gmail.com", IMAPPort: 993, SMTPHost: "smtp.gmail.com", SMTPPort: 465},
	"outlook":  {IMAPHost: "outlook.office365.com", IMAPPort: 993, SMTPHost: "smtp.office365.com", SMTPPort: 587},
	"qq":       {IMAPHost: "imap.qq.com", IMAPPort: 993, SMTPHost: "smtp.qq.com", SMTPPort: 465},
	"163":      {IMAPHost: "imap.163.com", IMAPPort: 993, SMTPHost: "smtp.163.com", SMTPPort: 465},
	"fastmail": {IMAPHost: "imap.fastmail.com", IMAPPort: 993, SMTPHost: "smtp.fastmail.com", SMTPPort: 465},
}

type emailEndpoints struct {
	IMAPHost      string
	IMAPPort      int
	SMTPHost      string
	SMTPPort      int
	Username      string
	Folder        string
	DraftsFolder  string
	RequireTLS    bool
	AllowInsecure bool // internal test loopback only
	TLSConfig     *tls.Config
}

func resolveEmailEndpoints(cfg ConnectorConfig) (emailEndpoints, error) {
	presetName := strings.ToLower(strSetting(cfg.Settings, "preset"))
	p := EmailPresets[presetName]
	ep := emailEndpoints{
		IMAPHost:     nonEmptyStr(strSetting(cfg.Settings, "imapHost"), p.IMAPHost),
		IMAPPort:     intSetting(cfg.Settings, "imapPort", p.IMAPPort),
		SMTPHost:     nonEmptyStr(strSetting(cfg.Settings, "smtpHost"), p.SMTPHost),
		SMTPPort:     intSetting(cfg.Settings, "smtpPort", p.SMTPPort),
		Username:     strSetting(cfg.Settings, "username"),
		Folder:       nonEmptyStr(strSetting(cfg.Settings, "folder"), "INBOX"),
		DraftsFolder: nonEmptyStr(strSetting(cfg.Settings, "draftsFolder"), "Drafts"),
		RequireTLS:   true,
	}
	if ep.IMAPPort == 0 {
		ep.IMAPPort = 993
	}
	if ep.SMTPPort == 0 {
		ep.SMTPPort = 465
	}
	if v, ok := cfg.Settings["requireTls"].(bool); ok && !v {
		if !allowInsecureTransportForTest {
			return ep, ErrInsecureTransport
		}
		ep.AllowInsecure = true
		ep.RequireTLS = false
	}
	if strings.TrimSpace(ep.Username) == "" {
		return ep, fmt.Errorf("%w: email username required", ErrBadConfig)
	}
	return ep, nil
}

func nonEmptyStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

type EmailMessage struct {
	UID       int    `json:"uid"`
	Subject   string `json:"subject"`
	From      string `json:"from"`
	To        string `json:"to"`
	Date      string `json:"date"`
	MessageID string `json:"messageId"`
	Body      string `json:"body"`
}

// PollEmail checks an IMAP inbox using UIDVALIDITY + LastUID with baseline priming on first connect.
func PollEmail(ctx context.Context, store *Store, cfg ConnectorConfig, password string) ([]bots.TriggerEvent, error) {
	return PollEmailWithDeliver(ctx, store, cfg, password, nil, nil)
}

// PollEmailWithDeliver checks an IMAP inbox and persists cursor advancement strictly
// up to messages that have been durably delivered via deliver(ev) (C1).
func PollEmailWithDeliver(
	ctx context.Context,
	store *Store,
	cfg ConnectorConfig,
	password string,
	guardLookup gatewaynet.LookupAll,
	deliver func(bots.TriggerEvent) error,
) ([]bots.TriggerEvent, error) {
	ep, err := resolveEmailEndpoints(cfg)
	if err != nil {
		return nil, err
	}
	c, err := dialIMAP(ctx, ep, guardLookup)
	if err != nil {
		return nil, err
	}
	defer c.Close()

	if err := c.Login(ep.Username, password); err != nil {
		return nil, err
	}
	uidValidity, err := c.Select(ep.Folder)
	if err != nil {
		return nil, err
	}

	type uidCursor struct {
		UIDValidity string `json:"uidValidity"`
		LastUID     int    `json:"lastUid"`
	}
	cursorKey := "imap:" + ep.Folder
	rawCur, primed, err := store.GetCursor(cfg.ID, cursorKey)
	if err != nil {
		return nil, err
	}
	var cur uidCursor
	if rawCur != "" {
		_ = json.Unmarshal([]byte(rawCur), &cur)
	}

	uidReset := !primed || (uidValidity != "" && cur.UIDValidity != "" && cur.UIDValidity != uidValidity)
	minSearchUID := 0
	if !uidReset && cur.LastUID > 0 {
		minSearchUID = cur.LastUID + 1
	}
	uids, err := c.UIDSearchRange(minSearchUID)
	if err != nil {
		return nil, err
	}

	if uidReset {
		baseline := 0
		if len(uids) > 0 {
			baseline = uids[len(uids)-1]
		}
		b, _ := json.Marshal(uidCursor{UIDValidity: uidValidity, LastUID: baseline})
		if err := store.SetCursor(cfg.ID, cursorKey, string(b), true); err != nil {
			return nil, err
		}
		return nil, nil
	}

	var events []bots.TriggerEvent
	targetBot := strSetting(cfg.Settings, "targetBotId")
	advancedUID := cur.LastUID
	for _, uid := range uids {
		if uid <= cur.LastUID {
			continue
		}
		msg, err := c.FetchMessage(uid)
		if err != nil {
			// Stop advancing cursor past failed UID so no email is silently skipped.
			break
		}
		ev := bots.TriggerEvent{
			BotID:               targetBot,
			TriggerKind:         "email",
			TaintedFromExternal: true,
			Payload: map[string]any{
				"connectorId": cfg.ID,
				"folder":      ep.Folder,
				"uid":         msg.UID,
				"subject":     msg.Subject,
				"from":        msg.From,
				"to":          msg.To,
				"date":        msg.Date,
				"messageId":   msg.MessageID,
				"body":        msg.Body,
			},
		}
		if deliver != nil {
			if derr := deliver(ev); derr != nil {
				if advancedUID > cur.LastUID {
					b, _ := json.Marshal(uidCursor{UIDValidity: uidValidity, LastUID: advancedUID})
					_ = store.SetCursor(cfg.ID, cursorKey, string(b), true)
				}
				return events, derr
			}
		}
		if uid > advancedUID {
			advancedUID = uid
		}
		events = append(events, ev)
	}
	b, _ := json.Marshal(uidCursor{UIDValidity: uidValidity, LastUID: advancedUID})
	if err := store.SetCursor(cfg.ID, cursorKey, string(b), true); err != nil {
		return nil, err
	}
	return events, nil
}

// ExecuteEmailAction executes email.read, email.draft.create, email.move_label, email.send, and email.reply.
func ExecuteEmailAction(ctx context.Context, cfg ConnectorConfig, password string, req bots.ConnectorRequest) (bots.ConnectorResponse, error) {
	return ExecuteEmailActionGuarded(ctx, cfg, password, req, nil)
}

func ExecuteEmailActionGuarded(
	ctx context.Context,
	cfg ConnectorConfig,
	password string,
	req bots.ConnectorRequest,
	guardLookup gatewaynet.LookupAll,
) (bots.ConnectorResponse, error) {
	ep, err := resolveEmailEndpoints(cfg)
	if err != nil {
		return bots.ConnectorResponse{}, err
	}
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "email.read":
		c, err := dialIMAP(ctx, ep, guardLookup)
		if err != nil {
			return bots.ConnectorResponse{}, err
		}
		defer c.Close()
		if err := c.Login(ep.Username, password); err != nil {
			return bots.ConnectorResponse{}, err
		}
		if _, err := c.Select(ep.Folder); err != nil {
			return bots.ConnectorResponse{}, err
		}
		uids, err := c.UIDSearchRange(0)
		if err != nil {
			return bots.ConnectorResponse{}, err
		}
		limit := paramInt(req.Params, "limit")
		if limit <= 0 {
			limit = 10
		}
		start := 0
		if len(uids) > limit {
			start = len(uids) - limit
		}
		msgs := make([]EmailMessage, 0, len(uids)-start)
		for _, uid := range uids[start:] {
			m, ferr := c.FetchMessage(uid)
			if ferr != nil {
				return bots.ConnectorResponse{}, ferr
			}
			msgs = append(msgs, m)
		}
		return bots.ConnectorResponse{Output: map[string]any{"messages": msgs, "count": len(msgs)}, Tainted: true}, nil

	case "email.draft.create":
		to, _ := req.Params["to"].(string)
		sub, _ := req.Params["subject"].(string)
		body, _ := req.Params["body"].(string)
		inReplyTo, _ := req.Params["inReplyTo"].(string)
		msgID, raw, err := buildRFC5322(ep.Username, to, sub, body, inReplyTo)
		if err != nil {
			return bots.ConnectorResponse{}, err
		}
		c, err := dialIMAP(ctx, ep, guardLookup)
		if err != nil {
			return bots.ConnectorResponse{}, err
		}
		defer c.Close()
		if err := c.Login(ep.Username, password); err != nil {
			return bots.ConnectorResponse{}, err
		}
		if err := c.AppendDraft(ep.DraftsFolder, raw); err != nil {
			return bots.ConnectorResponse{}, err
		}
		return bots.ConnectorResponse{Output: map[string]any{"drafted": true, "messageId": msgID}}, nil

	case "email.move_label":
		uid := paramInt(req.Params, "uid")
		targetFolder, _ := req.Params["targetFolder"].(string)
		if uid <= 0 || strings.TrimSpace(targetFolder) == "" {
			return bots.ConnectorResponse{}, fmt.Errorf("%w: uid and targetFolder required", ErrBadConfig)
		}
		qf, err := quoteIMAP(targetFolder)
		if err != nil {
			return bots.ConnectorResponse{}, err
		}
		c, err := dialIMAP(ctx, ep, guardLookup)
		if err != nil {
			return bots.ConnectorResponse{}, err
		}
		defer c.Close()
		if err := c.Login(ep.Username, password); err != nil {
			return bots.ConnectorResponse{}, err
		}
		caps, _ := c.Capabilities()
		if _, err := c.Select(ep.Folder); err != nil {
			return bots.ConnectorResponse{}, err
		}
		switch {
		case caps["MOVE"]:
			if _, err := c.cmd(fmt.Sprintf("UID MOVE %d %s", uid, qf)); err != nil {
				return bots.ConnectorResponse{}, err
			}
		case caps["UIDPLUS"]:
			if _, err := c.cmd(fmt.Sprintf("UID COPY %d %s", uid, qf)); err != nil {
				return bots.ConnectorResponse{}, err
			}
			if _, err := c.cmd(fmt.Sprintf(`UID STORE %d +FLAGS.SILENT (\Deleted)`, uid)); err != nil {
				return bots.ConnectorResponse{}, err
			}
			if _, err := c.cmd(fmt.Sprintf("UID EXPUNGE %d", uid)); err != nil {
				return bots.ConnectorResponse{}, err
			}
		default:
			return bots.ConnectorResponse{}, fmt.Errorf("%w: IMAP server supports neither MOVE nor UIDPLUS", ErrBadConfig)
		}
		return bots.ConnectorResponse{Output: map[string]any{"movedUid": uid, "targetFolder": targetFolder}}, nil

	case "email.send", "email.reply":
		to, _ := req.Params["to"].(string)
		sub, _ := req.Params["subject"].(string)
		body, _ := req.Params["body"].(string)
		inReplyTo, _ := req.Params["inReplyTo"].(string)
		rcpts, err := parseAndCheckRecipients(cfg, to)
		if err != nil {
			return bots.ConnectorResponse{}, err
		}
		msgID, raw, err := buildRFC5322(ep.Username, strings.Join(rcpts, ", "), sub, body, inReplyTo)
		if err != nil {
			return bots.ConnectorResponse{}, err
		}
		if err := sendSMTPTLS(ctx, ep, password, rcpts, raw, guardLookup); err != nil {
			return bots.ConnectorResponse{}, err
		}
		return bots.ConnectorResponse{Output: map[string]any{"sent": true, "to": strings.Join(rcpts, ", "), "messageId": msgID}}, nil

	default:
		return bots.ConnectorResponse{}, fmt.Errorf("%w: unsupported email action %q", ErrBadConfig, req.Action)
	}
}
