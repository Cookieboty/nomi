package connectors

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"net/textproto"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/google/uuid"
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
		allowTest, _ := cfg.Settings["_allowInsecureForTest"].(bool)
		if !allowTest {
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

// imapClient implements a minimal pure-Go stdlib IMAP4rev1 client over TLS.
type imapClient struct {
	conn   net.Conn
	r      *bufio.Reader
	w      *bufio.Writer
	seq    int
	server string
}

var (
	uidValidityRE = regexp.MustCompile(`UIDVALIDITY\s+(\d+)`)
	literalRE     = regexp.MustCompile(`\{(\d+)\}$`)
)

func dialIMAP(ep emailEndpoints) (*imapClient, error) {
	addr := net.JoinHostPort(ep.IMAPHost, strconv.Itoa(ep.IMAPPort))
	var conn net.Conn
	var err error
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if ep.RequireTLS {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, ep.TLSConfig)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	c := &imapClient{
		conn:   conn,
		r:      bufio.NewReader(conn),
		w:      bufio.NewWriter(conn),
		server: addr,
	}
	// Read greeting line.
	if _, err := c.readLine(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return c, nil
}

func (c *imapClient) Close() {
	if c.conn != nil {
		_ = c.conn.Close()
	}
}

func (c *imapClient) readLine() (string, error) {
	line, err := c.r.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func (c *imapClient) nextTag() string {
	c.seq++
	return fmt.Sprintf("A%04d", c.seq)
}

func quoteIMAP(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

func (c *imapClient) cmd(command string) ([]string, error) {
	tag := c.nextTag()
	if _, err := fmt.Fprintf(c.w, "%s %s\r\n", tag, command); err != nil {
		return nil, err
	}
	if err := c.w.Flush(); err != nil {
		return nil, err
	}
	var lines []string
	for {
		line, err := c.readLine()
		if err != nil {
			return nil, err
		}
		if m := literalRE.FindStringSubmatch(line); len(m) == 2 {
			n, _ := strconv.Atoi(m[1])
			buf := make([]byte, n)
			if _, err := io.ReadFull(c.r, buf); err != nil {
				return nil, err
			}
			// Read trailing line up to CRLF after literal.
			tail, _ := c.readLine()
			lines = append(lines, line+"\n"+string(buf)+tail)
			continue
		}
		if strings.HasPrefix(line, tag+" ") {
			rest := strings.TrimPrefix(line, tag+" ")
			if strings.HasPrefix(rest, "OK") {
				return lines, nil
			}
			return lines, fmt.Errorf("imap error: %s", line)
		}
		lines = append(lines, line)
	}
}

func (c *imapClient) Login(user, pass string) error {
	_, err := c.cmd("LOGIN " + quoteIMAP(user) + " " + quoteIMAP(pass))
	return err
}

func (c *imapClient) Select(folder string) (uidValidity string, err error) {
	lines, err := c.cmd("SELECT " + quoteIMAP(folder))
	if err != nil {
		return "", err
	}
	for _, l := range lines {
		if m := uidValidityRE.FindStringSubmatch(l); len(m) == 2 {
			uidValidity = m[1]
			break
		}
	}
	return uidValidity, nil
}

func (c *imapClient) UIDSearchAll() ([]int, error) {
	lines, err := c.cmd("UID SEARCH ALL")
	if err != nil {
		return nil, err
	}
	var uids []int
	for _, l := range lines {
		if strings.HasPrefix(l, "* SEARCH") {
			fields := strings.Fields(strings.TrimPrefix(l, "* SEARCH"))
			for _, f := range fields {
				if n, err := strconv.Atoi(f); err == nil && n > 0 {
					uids = append(uids, n)
				}
			}
		}
	}
	slices.Sort(uids)
	return uids, nil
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

func (c *imapClient) FetchMessage(uid int) (EmailMessage, error) {
	lines, err := c.cmd(fmt.Sprintf("UID FETCH %d (BODY.PEEK[HEADER.FIELDS (FROM TO SUBJECT DATE MESSAGE-ID)] BODY.PEEK[TEXT])", uid))
	if err != nil {
		return EmailMessage{}, err
	}
	msg := EmailMessage{UID: uid}
	joined := strings.Join(lines, "\n")
	// Extract header section & body text from collected untagged responses.
	parts := strings.Split(joined, "\n")
	var hdrLines []string
	inBody := false
	var bodyLines []string
	for _, l := range parts {
		if strings.HasPrefix(l, "* ") || l == ")" {
			continue
		}
		if !inBody && l == "" && len(hdrLines) > 0 {
			inBody = true
			continue
		}
		if !inBody {
			if strings.Contains(l, ":") || strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t") {
				hdrLines = append(hdrLines, l)
			}
		} else {
			bodyLines = append(bodyLines, l)
		}
	}
	if len(hdrLines) > 0 {
		tp := textproto.NewReader(bufio.NewReader(strings.NewReader(strings.Join(hdrLines, "\r\n") + "\r\n\r\n")))
		if hdr, err := tp.ReadMIMEHeader(); err == nil {
			msg.Subject = hdr.Get("Subject")
			msg.From = hdr.Get("From")
			msg.To = hdr.Get("To")
			msg.Date = hdr.Get("Date")
			msg.MessageID = hdr.Get("Message-Id")
		}
	}
	msg.Body = strings.TrimSpace(strings.Join(bodyLines, "\n"))
	return msg, nil
}

func (c *imapClient) AppendDraft(draftsFolder, rawRFC5322 string) error {
	tag := c.nextTag()
	if _, err := fmt.Fprintf(c.w, "%s APPEND %s (\\Draft) {%d}\r\n", tag, quoteIMAP(draftsFolder), len(rawRFC5322)); err != nil {
		return err
	}
	if err := c.w.Flush(); err != nil {
		return err
	}
	cont, err := c.readLine()
	if err != nil {
		return err
	}
	if !strings.HasPrefix(cont, "+") {
		return fmt.Errorf("imap append rejected: %s", cont)
	}
	if _, err := fmt.Fprintf(c.w, "%s\r\n", rawRFC5322); err != nil {
		return err
	}
	if err := c.w.Flush(); err != nil {
		return err
	}
	for {
		line, err := c.readLine()
		if err != nil {
			return err
		}
		if strings.HasPrefix(line, tag+" ") {
			if strings.HasPrefix(strings.TrimPrefix(line, tag+" "), "OK") {
				return nil
			}
			return fmt.Errorf("imap append failed: %s", line)
		}
	}
}

func buildRFC5322(from, to, subject, body, inReplyTo string) (string, string) {
	msgID := fmt.Sprintf("<%s@nomi.local>", uuid.NewString())
	var sb strings.Builder
	sb.WriteString("From: " + from + "\r\n")
	sb.WriteString("To: " + to + "\r\n")
	sb.WriteString("Subject: " + subject + "\r\n")
	sb.WriteString("Message-ID: " + msgID + "\r\n")
	if inReplyTo != "" {
		sb.WriteString("In-Reply-To: " + inReplyTo + "\r\n")
		sb.WriteString("References: " + inReplyTo + "\r\n")
	}
	sb.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	sb.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n")
	sb.WriteString(body)
	return msgID, sb.String()
}

func checkRecipientAllowlist(cfg ConnectorConfig, to string) error {
	raw, ok := cfg.Settings["allowedRecipientDomains"].([]any)
	if !ok || len(raw) == 0 {
		return nil
	}
	var allowed []string
	for _, x := range raw {
		allowed = append(allowed, strings.ToLower(strings.TrimSpace(fmt.Sprint(x))))
	}
	for _, addr := range strings.Split(to, ",") {
		addr = strings.TrimSpace(addr)
		if addr == "" {
			continue
		}
		at := strings.LastIndex(addr, "@")
		if at < 0 {
			return fmt.Errorf("%w: invalid recipient %s", ErrRecipientDenied, addr)
		}
		dom := strings.ToLower(strings.TrimRight(addr[at+1:], "> "))
		if !slices.Contains(allowed, dom) {
			return fmt.Errorf("%w: domain %s not allowed", ErrRecipientDenied, dom)
		}
	}
	return nil
}

func sendSMTPTLS(ep emailEndpoints, password, to, msgRaw string) error {
	addr := net.JoinHostPort(ep.SMTPHost, strconv.Itoa(ep.SMTPPort))
	auth := smtp.PlainAuth("", ep.Username, password, ep.SMTPHost)

	var client *smtp.Client
	var err error
	if ep.RequireTLS && ep.SMTPPort == 465 {
		conn, derr := tls.Dial("tcp", addr, ep.TLSConfig)
		if derr != nil {
			return derr
		}
		client, err = smtp.NewClient(conn, ep.SMTPHost)
	} else {
		client, err = smtp.Dial(addr)
		if err == nil && ep.RequireTLS {
			if err = client.StartTLS(&tls.Config{ServerName: ep.SMTPHost, MinVersion: tls.VersionTLS12}); err != nil {
				_ = client.Close()
				return err
			}
		}
	}
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()

	if password != "" {
		if ok, _ := client.Extension("AUTH"); ok {
			if err := client.Auth(auth); err != nil {
				return err
			}
		}
	}
	if err := client.Mail(ep.Username); err != nil {
		return err
	}
	for _, rcpt := range strings.Split(to, ",") {
		rcpt = strings.TrimSpace(rcpt)
		if rcpt != "" {
			if err := client.Rcpt(rcpt); err != nil {
				return err
			}
		}
	}
	wc, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write([]byte(msgRaw)); err != nil {
		_ = wc.Close()
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return client.Quit()
}

// PollEmail checks an IMAP inbox using UIDVALIDITY + LastUID with baseline priming on first connect.
func PollEmail(store *Store, cfg ConnectorConfig, password string) ([]bots.TriggerEvent, error) {
	ep, err := resolveEmailEndpoints(cfg)
	if err != nil {
		return nil, err
	}
	c, err := dialIMAP(ep)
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
	uids, err := c.UIDSearchAll()
	if err != nil {
		return nil, err
	}

	type uidCursor struct {
		UIDValidity string `json:"uidValidity"`
		LastUID     int    `json:"lastUid"`
	}
	cursorKey := "imap:" + ep.Folder
	rawCur, primed, _ := store.GetCursor(cfg.ID, cursorKey)
	var cur uidCursor
	if rawCur != "" {
		_ = json.Unmarshal([]byte(rawCur), &cur)
	}

	maxUID := cur.LastUID
	if len(uids) > 0 && uids[len(uids)-1] > maxUID {
		maxUID = uids[len(uids)-1]
	}

	// First connect or UIDVALIDITY reset: prime baseline without firing old inbox messages.
	if !primed || (uidValidity != "" && cur.UIDValidity != "" && cur.UIDValidity != uidValidity) {
		b, _ := json.Marshal(uidCursor{UIDValidity: uidValidity, LastUID: maxUID})
		_ = store.SetCursor(cfg.ID, cursorKey, string(b), true)
		return nil, nil
	}

	var events []bots.TriggerEvent
	targetBot := strSetting(cfg.Settings, "targetBotId")
	for _, uid := range uids {
		if uid <= cur.LastUID {
			continue
		}
		msg, err := c.FetchMessage(uid)
		if err != nil {
			continue
		}
		events = append(events, bots.TriggerEvent{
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
		})
	}
	b, _ := json.Marshal(uidCursor{UIDValidity: uidValidity, LastUID: maxUID})
	_ = store.SetCursor(cfg.ID, cursorKey, string(b), true)
	return events, nil
}

// ExecuteEmailAction executes email.read, email.draft.create, email.move_label, email.send, and email.reply.
func ExecuteEmailAction(cfg ConnectorConfig, password string, req bots.ConnectorRequest) (bots.ConnectorResponse, error) {
	ep, err := resolveEmailEndpoints(cfg)
	if err != nil {
		return bots.ConnectorResponse{}, err
	}
	switch req.Action {
	case "email.read":
		c, err := dialIMAP(ep)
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
		uids, err := c.UIDSearchAll()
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
			if m, err := c.FetchMessage(uid); err == nil {
				msgs = append(msgs, m)
			}
		}
		return bots.ConnectorResponse{Output: map[string]any{"messages": msgs, "count": len(msgs)}, Tainted: true}, nil

	case "email.draft.create":
		to, _ := req.Params["to"].(string)
		sub, _ := req.Params["subject"].(string)
		body, _ := req.Params["body"].(string)
		inReplyTo, _ := req.Params["inReplyTo"].(string)
		msgID, raw := buildRFC5322(ep.Username, to, sub, body, inReplyTo)
		c, err := dialIMAP(ep)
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
		c, err := dialIMAP(ep)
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
		if _, err := c.cmd(fmt.Sprintf("UID COPY %d %s", uid, quoteIMAP(targetFolder))); err != nil {
			return bots.ConnectorResponse{}, err
		}
		_, _ = c.cmd(fmt.Sprintf(`UID STORE %d +FLAGS (\Deleted)`, uid))
		return bots.ConnectorResponse{Output: map[string]any{"movedUid": uid, "targetFolder": targetFolder}}, nil

	case "email.send", "email.reply":
		to, _ := req.Params["to"].(string)
		sub, _ := req.Params["subject"].(string)
		body, _ := req.Params["body"].(string)
		inReplyTo, _ := req.Params["inReplyTo"].(string)
		if err := checkRecipientAllowlist(cfg, to); err != nil {
			return bots.ConnectorResponse{}, err
		}
		msgID, raw := buildRFC5322(ep.Username, to, sub, body, inReplyTo)
		if err := sendSMTPTLS(ep, password, to, raw); err != nil {
			return bots.ConnectorResponse{}, err
		}
		return bots.ConnectorResponse{Output: map[string]any{"sent": true, "to": to, "messageId": msgID}}, nil

	default:
		return bots.ConnectorResponse{}, fmt.Errorf("%w: unsupported email action %q", ErrBadConfig, req.Action)
	}
}
