package connectors

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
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

	gatewaynet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	"github.com/google/uuid"
)

const maxIMAPLiteralBytes = 10 << 20 // 10 MiB safety cap against malicious server OOM

var (
	// allowInsecureTransportForTest and allowLoopbackEmailForTest are strictly toggled
	// by internal Go unit tests only. Never configurable via connector settings JSON/RPC.
	allowInsecureTransportForTest bool
	allowLoopbackEmailForTest     bool
)

var (
	uidValidityRE = regexp.MustCompile(`UIDVALIDITY\s+(\d+)`)
	literalRE     = regexp.MustCompile(`\{(\d+)\+?\}$`)
)

// imapSegment represents either an untagged text line or a line immediately followed
// by a length-delimited IMAP {n} literal payload.
type imapSegment struct {
	Line    string
	Literal []byte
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

// dialGuardedEmailTCP validates the email server hostname against SSRF / private IP rules
// (unless internal unit test loopback is enabled) and dials the pinned resolved IP directly
// to prevent DNS rebinding (S18).
func dialGuardedEmailTCP(
	ctx context.Context,
	host string,
	port int,
	timeout time.Duration,
	lookup gatewaynet.LookupAll,
) (net.Conn, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(host)
	if trimmed == "" || port <= 0 {
		return nil, fmt.Errorf("%w: email server host and port required", ErrBadConfig)
	}
	dialer := &net.Dialer{Timeout: timeout}
	if allowLoopbackEmailForTest {
		return dialer.DialContext(ctx, "tcp", net.JoinHostPort(trimmed, strconv.Itoa(port)))
	}
	if lookup == nil && !gatewaynet.IsPrivateHost(trimmed) {
		if conn, usedProxy, perr := gatewaynet.DialThroughActiveProxy(ctx, dialer, "https", trimmed, port); usedProxy {
			return conn, perr
		}
	}
	target := "https://" + net.JoinHostPort(trimmed, strconv.Itoa(port))
	_, addrs, err := gatewaynet.ResolveUpstreamAddresses(ctx, target, gatewaynet.GuardOpts{
		LookupAll: lookup,
	})
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("%w: no public addresses resolved for %s", ErrBadConfig, trimmed)
	}
	var lastErr error
	for _, a := range addrs {
		conn, derr := dialer.DialContext(ctx, "tcp", net.JoinHostPort(a.Address, strconv.Itoa(port)))
		if derr == nil {
			return conn, nil
		}
		lastErr = derr
	}
	return nil, lastErr
}

func dialIMAP(ctx context.Context, ep emailEndpoints, lookup gatewaynet.LookupAll) (*imapClient, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rawConn, err := dialGuardedEmailTCP(ctx, ep.IMAPHost, ep.IMAPPort, 10*time.Second, lookup)
	if err != nil {
		return nil, err
	}
	conn := rawConn
	if ep.RequireTLS {
		tlsCfg := &tls.Config{ServerName: ep.IMAPHost, MinVersion: tls.VersionTLS12}
		if ep.TLSConfig != nil {
			tlsCfg = ep.TLSConfig.Clone()
			if tlsCfg.ServerName == "" {
				tlsCfg.ServerName = ep.IMAPHost
			}
		}
		tlsConn := tls.Client(rawConn, tlsCfg)
		if err := applyConnDeadline(ctx, tlsConn, 10*time.Second); err != nil {
			_ = rawConn.Close()
			return nil, err
		}
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return nil, err
		}
		conn = tlsConn
	}
	if err := applyConnDeadline(ctx, conn, 15*time.Second); err != nil {
		_ = conn.Close()
		return nil, err
	}
	stopCtx := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now())
	})
	addr := net.JoinHostPort(ep.IMAPHost, strconv.Itoa(ep.IMAPPort))
	c := &imapClient{
		ctx:     ctx,
		stopCtx: stopCtx,
		conn:    conn,
		r:       bufio.NewReader(conn),
		w:       bufio.NewWriter(conn),
		server:  addr,
	}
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

// cmdSegments executes an IMAP command and preserves each {n} literal payload in its own
// segment instead of flattening into untagged line arrays (A7).
func (c *imapClient) cmdSegments(command string) ([]imapSegment, error) {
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
	var segs []imapSegment
	for {
		line, err := c.readLine()
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(line, tag+" ") {
			rest := strings.TrimPrefix(line, tag+" ")
			if strings.HasPrefix(rest, "OK") {
				return segs, nil
			}
			return segs, fmt.Errorf("imap error: %s", line)
		}
		curLine := line
		if !literalRE.MatchString(curLine) {
			segs = append(segs, imapSegment{Line: curLine})
			continue
		}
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
			segs = append(segs, imapSegment{Line: curLine, Literal: buf})
			tail, err := c.readLine()
			if err != nil {
				return nil, err
			}
			if tail == "" {
				break
			}
			if !literalRE.MatchString(tail) {
				segs = append(segs, imapSegment{Line: tail})
				break
			}
			curLine = tail
		}
	}
}

func (c *imapClient) cmd(command string) ([]string, error) {
	segs, err := c.cmdSegments(command)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, seg := range segs {
		if seg.Line != "" {
			lines = append(lines, seg.Line)
		}
		if len(seg.Literal) > 0 {
			norm := strings.ReplaceAll(string(seg.Literal), "\r\n", "\n")
			lines = append(lines, strings.Split(norm, "\n")...)
		}
	}
	return lines, nil
}

func (c *imapClient) Capabilities() (map[string]bool, error) {
	lines, err := c.cmd("CAPABILITY")
	if err != nil {
		return nil, err
	}
	caps := make(map[string]bool)
	for _, l := range lines {
		if strings.HasPrefix(strings.ToUpper(l), "* CAPABILITY ") {
			fields := strings.Fields(l)[2:]
			for _, f := range fields {
				caps[strings.ToUpper(strings.TrimSpace(f))] = true
			}
		}
	}
	return caps, nil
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

func parseHeaderBytes(raw []byte, msg *EmailMessage) {
	norm := strings.ReplaceAll(string(raw), "\r\n", "\n")
	crlf := strings.ReplaceAll(strings.TrimRight(norm, "\r\n"), "\n", "\r\n") + "\r\n\r\n"
	tp := textproto.NewReader(bufio.NewReader(strings.NewReader(crlf)))
	if hdr, err := tp.ReadMIMEHeader(); err == nil {
		msg.Subject = hdr.Get("Subject")
		msg.From = hdr.Get("From")
		msg.To = hdr.Get("To")
		msg.Date = hdr.Get("Date")
		msg.MessageID = hdr.Get("Message-Id")
	}
}

func (c *imapClient) FetchMessage(uid int) (EmailMessage, error) {
	segs, err := c.cmdSegments(fmt.Sprintf("UID FETCH %d (BODY.PEEK[HEADER.FIELDS (FROM TO SUBJECT DATE MESSAGE-ID)] BODY.PEEK[TEXT])", uid))
	if err != nil {
		return EmailMessage{}, err
	}
	msg := EmailMessage{UID: uid}
	parsedHdr := false
	parsedBody := false
	for _, seg := range segs {
		if len(seg.Literal) == 0 {
			continue
		}
		upper := strings.ToUpper(seg.Line)
		switch {
		case strings.Contains(upper, "HEADER"):
			parseHeaderBytes(seg.Literal, &msg)
			parsedHdr = true
		case strings.Contains(upper, "BODY[TEXT]") || strings.Contains(upper, "BODY.PEEK[TEXT]"):
			msg.Body = strings.TrimSpace(strings.ReplaceAll(string(seg.Literal), "\r\n", "\n"))
			parsedBody = true
		default:
			if !parsedHdr && bytes.Contains(seg.Literal, []byte(":")) {
				// Full RFC822 literal fallback if server returned HEADER+BODY together.
				norm := strings.ReplaceAll(string(seg.Literal), "\r\n", "\n")
				if head, body, ok := strings.Cut(norm, "\n\n"); ok {
					parseHeaderBytes([]byte(head), &msg)
					msg.Body = strings.TrimSpace(body)
					parsedHdr, parsedBody = true, true
					continue
				}
			}
			if !parsedBody {
				msg.Body = strings.TrimSpace(strings.ReplaceAll(string(seg.Literal), "\r\n", "\n"))
				parsedBody = true
			}
		}
	}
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
		if len(allowed) > 0 {
			at := strings.LastIndexByte(clean, '@')
			if at < 0 {
				return nil, fmt.Errorf("%w: invalid address %q", ErrRecipientDenied, clean)
			}
			dom := strings.ToLower(clean[at+1:])
			if !slices.Contains(allowed, dom) {
				return nil, fmt.Errorf("%w: recipient domain %q not in allowlist", ErrRecipientDenied, dom)
			}
		}
		cleanAddrs = append(cleanAddrs, clean)
	}
	return cleanAddrs, nil
}

func sendSMTPTLS(
	ctx context.Context,
	ep emailEndpoints,
	password string,
	rcpts []string,
	msgRaw string,
	lookup gatewaynet.LookupAll,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	rawConn, err := dialGuardedEmailTCP(ctx, ep.SMTPHost, ep.SMTPPort, 15*time.Second, lookup)
	if err != nil {
		return err
	}
	conn := rawConn
	if ep.RequireTLS && ep.SMTPPort == 465 {
		tlsCfg := &tls.Config{ServerName: ep.SMTPHost, MinVersion: tls.VersionTLS12}
		if ep.TLSConfig != nil {
			tlsCfg = ep.TLSConfig.Clone()
			if tlsCfg.ServerName == "" {
				tlsCfg.ServerName = ep.SMTPHost
			}
		}
		tlsConn := tls.Client(rawConn, tlsCfg)
		if err := applyConnDeadline(ctx, tlsConn, 20*time.Second); err != nil {
			_ = rawConn.Close()
			return err
		}
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return err
		}
		conn = tlsConn
	}
	if err := applyConnDeadline(ctx, conn, 20*time.Second); err != nil {
		_ = conn.Close()
		return err
	}
	stopCtx := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now())
	})
	defer stopCtx()

	auth := smtp.PlainAuth("", ep.Username, password, ep.SMTPHost)
	client, err := smtp.NewClient(conn, ep.SMTPHost)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer func() { _ = client.Close() }()
	if ep.RequireTLS && ep.SMTPPort != 465 {
		tlsCfg := &tls.Config{ServerName: ep.SMTPHost, MinVersion: tls.VersionTLS12}
		if ep.TLSConfig != nil {
			tlsCfg = ep.TLSConfig.Clone()
			if tlsCfg.ServerName == "" {
				tlsCfg.ServerName = ep.SMTPHost
			}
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
