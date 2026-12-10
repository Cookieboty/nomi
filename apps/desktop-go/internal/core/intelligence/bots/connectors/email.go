package connectors

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/mail"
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

const maxIMAPLiteralBytes = 10 << 20 // 10 MiB safety cap against malicious server OOM

// allowInsecureTransportForTest is strictly toggled by internal Go unit tests only.
// Never configurable via connector settings JSON/RPC.
var allowInsecureTransportForTest bool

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

// imapClient implements a minimal pure-Go stdlib IMAP4rev1 client over TLS.
type imapClient struct {
	ctx     context.Context
	stopCtx func() bool
	conn    net.Conn
	r       *bufio.Reader
	w       *bufio.Writer
	seq     int
	server  string
}

func applyConnDeadline(ctx context.Context, conn net.Conn, fallback time.Duration) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if conn == nil {
		return nil
	}
	dl := time.Now().Add(fallback)
	if ctx != nil {
		if ctxDL, ok := ctx.Deadline(); ok && ctxDL.Before(dl) {
			dl = ctxDL
		}
	}
	return conn.SetDeadline(dl)
}

var (
	uidValidityRE  = regexp.MustCompile(`UIDVALIDITY\s+(\d+)`)
	literalRE      = regexp.MustCompile(`\{(\d+)\}$`)
	imapBodyFrameRE = regexp.MustCompile(`(?i)^\s*BODY(?:\.PEEK)?\[[^\]]*\]\s*(?:\{\d+\})?\s*$`)
)

func dialIMAP(ctx context.Context, ep emailEndpoints) (*imapClient, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	addr := net.JoinHostPort(ep.IMAPHost, strconv.Itoa(ep.IMAPPort))
	var conn net.Conn
	var err error
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if ep.RequireTLS {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: ep.TLSConfig}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	if err := applyConnDeadline(ctx, conn, 15*time.Second); err != nil {
		_ = conn.Close()
		return nil, err
	}
	stopCtx := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now())
	})
	c := &imapClient{
		ctx:     ctx,
		stopCtx: stopCtx,
		conn:    conn,
		r:       bufio.NewReader(conn),
		w:       bufio.NewWriter(conn),
		server:  addr,
	}
	// Read greeting line.
	if _, err := c.readLine(); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (c *imapClient) Close() {
	if c.stopCtx != nil {
		c.stopCtx()
	}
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

func quoteIMAP(s string) (string, error) {
	if strings.ContainsAny(s, "\r\n\x00") {
		return "", fmt.Errorf("%w: invalid control character in IMAP argument", ErrBadConfig)
	}
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`, nil
}

func (c *imapClient) cmd(command string) ([]string, error) {
	if err := applyConnDeadline(c.ctx, c.conn, 15*time.Second); err != nil {
		return nil, err
	}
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
		if literalRE.MatchString(line) {
			lines = append(lines, line)
			curLine := line
			for {
				m := literalRE.FindStringSubmatch(curLine)
				if len(m) != 2 {
					break
				}
				n, err := strconv.Atoi(m[1])
				if err != nil || n < 0 || n > maxIMAPLiteralBytes {
					return nil, fmt.Errorf("%w: imap literal size %d exceeds safety bound", ErrBadConfig, n)
				}
				buf := make([]byte, n)
				if _, err := io.ReadFull(c.r, buf); err != nil {
					return nil, err
				}
				lines = append(lines, strings.Split(strings.ReplaceAll(string(buf), "\r\n", "\n"), "\n")...)
				tail, err := c.readLine()
				if err != nil {
					return nil, err
				}
				if tail != "" {
					if !literalRE.MatchString(tail) {
						lines = append(lines, tail)
					} else if stripped := strings.TrimSpace(literalRE.ReplaceAllString(tail, "")); stripped != "" {
						lines = append(lines, stripped)
					}
				}
				curLine = tail
			}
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
	qu, err := quoteIMAP(user)
	if err != nil {
		return err
	}
	qp, err := quoteIMAP(pass)
	if err != nil {
		return err
	}
	_, err = c.cmd("LOGIN " + qu + " " + qp)
	return err
}

func (c *imapClient) Select(folder string) (uidValidity string, err error) {
	qf, err := quoteIMAP(folder)
	if err != nil {
		return "", err
	}
	lines, err := c.cmd("SELECT " + qf)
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

func (c *imapClient) UIDSearchRange(minUID int) ([]int, error) {
	q := "UID SEARCH ALL"
	if minUID > 1 {
		q = fmt.Sprintf("UID SEARCH UID %d:*", minUID)
	}
	lines, err := c.cmd(q)
	if err != nil {
		return nil, err
	}
	var uids []int
	for _, l := range lines {
		if strings.HasPrefix(l, "* SEARCH") {
			fields := strings.Fields(strings.TrimPrefix(l, "* SEARCH"))
			for _, f := range fields {
				if n, err := strconv.Atoi(f); err == nil && n > 0 && (minUID <= 1 || n >= minUID) {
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
		if strings.HasPrefix(l, "* ") || l == ")" || imapBodyFrameRE.MatchString(l) {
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
	qf, err := quoteIMAP(draftsFolder)
	if err != nil {
		return err
	}
	if err := applyConnDeadline(c.ctx, c.conn, 15*time.Second); err != nil {
		return err
	}
	tag := c.nextTag()
	if _, err := fmt.Fprintf(c.w, "%s APPEND %s (\\Draft) {%d}\r\n", tag, qf, len(rawRFC5322)); err != nil {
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

func buildRFC5322(from, to, subject, body, inReplyTo string) (string, string, error) {
	for _, field := range []string{from, to, subject, inReplyTo} {
		if strings.ContainsAny(field, "\r\n\x00") {
			return "", "", fmt.Errorf("%w: control character rejected in RFC5322 email header", ErrBadConfig)
		}
	}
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
	return msgID, sb.String(), nil
}

func parseAndCheckRecipients(cfg ConnectorConfig, to string) ([]string, error) {
	if strings.ContainsAny(to, "\r\n\x00") {
		return nil, fmt.Errorf("%w: invalid control character in recipient", ErrRecipientDenied)
	}
	parsed, err := mail.ParseAddressList(to)
	if err != nil || len(parsed) == 0 {
		return nil, fmt.Errorf("%w: valid email recipient required", ErrRecipientDenied)
	}
	var allowed []string
	if raw, ok := cfg.Settings["allowedRecipientDomains"].([]any); ok && len(raw) > 0 {
		for _, x := range raw {
			d := strings.ToLower(strings.TrimSpace(fmt.Sprint(x)))
			if d != "" {
				allowed = append(allowed, d)
			}
		}
	}
	cleanAddrs := make([]string, 0, len(parsed))
	for _, addr := range parsed {
		clean := strings.TrimSpace(addr.Address)
		if clean == "" || strings.ContainsAny(clean, "\r\n<> \t") {
			return nil, fmt.Errorf("%w: invalid recipient %q", ErrRecipientDenied, clean)
		}
		at := strings.LastIndex(clean, "@")
		if at <= 0 || at >= len(clean)-1 {
			return nil, fmt.Errorf("%w: invalid recipient %q", ErrRecipientDenied, clean)
		}
		dom := strings.ToLower(clean[at+1:])
		if len(allowed) > 0 && !slices.Contains(allowed, dom) {
			return nil, fmt.Errorf("%w: domain %s not allowed", ErrRecipientDenied, dom)
		}
		cleanAddrs = append(cleanAddrs, clean)
	}
	return cleanAddrs, nil
}

func sendSMTPTLS(ctx context.Context, ep emailEndpoints, password string, rcpts []string, msgRaw string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	addr := net.JoinHostPort(ep.SMTPHost, strconv.Itoa(ep.SMTPPort))
	auth := smtp.PlainAuth("", ep.Username, password, ep.SMTPHost)
	dialer := &net.Dialer{Timeout: 15 * time.Second}

	var conn net.Conn
	var err error
	if ep.RequireTLS && ep.SMTPPort == 465 {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: ep.TLSConfig}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	if err := applyConnDeadline(ctx, conn, 20*time.Second); err != nil {
		_ = conn.Close()
		return err
	}
	stopCtx := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now())
	})
	defer stopCtx()
	client, err := smtp.NewClient(conn, ep.SMTPHost)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer func() { _ = client.Close() }()
	if ep.RequireTLS && ep.SMTPPort != 465 {
		tlsCfg := &tls.Config{ServerName: ep.SMTPHost, MinVersion: tls.VersionTLS12}
		if ep.TLSConfig != nil {
			tlsCfg = ep.TLSConfig
		}
		if err = client.StartTLS(tlsCfg); err != nil {
			return err
		}
	}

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
	for _, rcpt := range rcpts {
		if err := client.Rcpt(rcpt); err != nil {
			return err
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
func PollEmail(ctx context.Context, store *Store, cfg ConnectorConfig, password string) ([]bots.TriggerEvent, error) {
	ep, err := resolveEmailEndpoints(cfg)
	if err != nil {
		return nil, err
	}
	c, err := dialIMAP(ctx, ep)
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

	// First connect or UIDVALIDITY reset: prime baseline strictly using current mailbox UIDs (ignoring stale cur.LastUID).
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
		if uid > advancedUID {
			advancedUID = uid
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
	b, _ := json.Marshal(uidCursor{UIDValidity: uidValidity, LastUID: advancedUID})
	if err := store.SetCursor(cfg.ID, cursorKey, string(b), true); err != nil {
		return nil, err
	}
	return events, nil
}

// ExecuteEmailAction executes email.read, email.draft.create, email.move_label, email.send, and email.reply.
func ExecuteEmailAction(ctx context.Context, cfg ConnectorConfig, password string, req bots.ConnectorRequest) (bots.ConnectorResponse, error) {
	ep, err := resolveEmailEndpoints(cfg)
	if err != nil {
		return bots.ConnectorResponse{}, err
	}
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "email.read":
		c, err := dialIMAP(ctx, ep)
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
		c, err := dialIMAP(ctx, ep)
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
		c, err := dialIMAP(ctx, ep)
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
		if _, err := c.cmd(fmt.Sprintf("UID COPY %d %s", uid, qf)); err != nil {
			return bots.ConnectorResponse{}, err
		}
		if _, err := c.cmd(fmt.Sprintf(`UID STORE %d +FLAGS (\Deleted)`, uid)); err != nil {
			return bots.ConnectorResponse{}, err
		}
		if _, err := c.cmd("EXPUNGE"); err != nil {
			return bots.ConnectorResponse{}, err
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
		if err := sendSMTPTLS(ctx, ep, password, rcpts, raw); err != nil {
			return bots.ConnectorResponse{}, err
		}
		return bots.ConnectorResponse{Output: map[string]any{"sent": true, "to": strings.Join(rcpts, ", "), "messageId": msgID}}, nil

	default:
		return bots.ConnectorResponse{}, fmt.Errorf("%w: unsupported email action %q", ErrBadConfig, req.Action)
	}
}
