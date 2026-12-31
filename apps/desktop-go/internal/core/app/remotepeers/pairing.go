package remotepeers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"unicode"

	"github.com/coder/websocket"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/relaycrypto"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/staticlink"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sshremote"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/mobilecprelay"
)

// CancelPairing cancels any in-flight SSH / payload / short-code pairing operation.
func (s *Service) CancelPairing() {
	s.pairMu.Lock()
	cancel := s.pairCtx
	s.pairCtx = nil
	s.pairMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Service) beginPairCtx(parent context.Context) (context.Context, func()) {
	s.CancelPairing()
	ctx, cancel := context.WithCancel(parent)
	s.pairMu.Lock()
	s.pairCtx = cancel
	s.pairMu.Unlock()
	return ctx, func() {
		s.pairMu.Lock()
		s.pairCtx = nil
		s.pairMu.Unlock()
		cancel()
	}
}

// CreateStaticLink creates a nomi-link://v1 static connection link using the local relay
// settings (or explicit overrides), persists the peer as awaiting connection, and starts
// its worker. The plaintext link URI is returned only once here.
func (s *Service) CreateStaticLink(name string, scopes []string, relayURL, relayAccess string) (CreateStaticLinkResult, error) {
	if relayURL == "" && s.opts.LocalRelay != nil {
		_, curURL, curSecret := s.opts.LocalRelay.RelayConfigSnapshot()
		relayURL = curURL
		if relayAccess == "" {
			relayAccess = curSecret
		}
	}
	if relayURL == "" {
		return CreateStaticLinkResult{}, &contract.Error{Code: "BAD_INPUT", Message: "relay URL is required to create a static link"}
	}
	uri, payload, derived, err := staticlink.Generate(relayURL, relayAccess, name, scopes)
	if err != nil {
		return CreateStaticLinkResult{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
	}
	label := payload.N
	if label == "" {
		label = "remote-" + shortID(derived.MailboxID)
	}
	rec := PeerRecord{
		ID:             derived.DeviceID,
		Name:           label,
		RelayMailbox:   derived.MailboxID,
		RelayURL:       payload.R,
		HasRelayAccess: payload.A != "",
		Scopes:         payload.S,
		StaticLink:     true,
	}
	if err := s.store.upsert(rec, &peerSecrets{
		Token:       derived.DeviceToken,
		RelayKey:    derived.RelayKeyB64,
		RelayAccess: payload.A,
	}); err != nil {
		return CreateStaticLinkResult{}, err
	}
	s.ensureWorker(rec.ID)
	s.emitChanged()
	return CreateStaticLinkResult{Peer: s.viewOf(rec.ID), Link: uri}, nil
}

// ImportStaticLink validates a nomi-link://v1 URI, derives credentials deterministically,
// stores them in the keyring, and connects over the relay immediately.
func (s *Service) ImportStaticLink(uri, nameOverride string) (PeerView, error) {
	payload, derived, err := staticlink.Parse(uri)
	if err != nil {
		return PeerView{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
	}
	label := strings.TrimSpace(nameOverride)
	if label == "" {
		label = payload.N
	}
	if label == "" {
		label = "remote-" + shortID(derived.MailboxID)
	}
	rec := PeerRecord{
		ID:             derived.DeviceID,
		Name:           label,
		RelayMailbox:   derived.MailboxID,
		RelayURL:       payload.R,
		HasRelayAccess: payload.A != "",
		Scopes:         payload.S,
		StaticLink:     true,
	}
	if err := s.store.upsert(rec, &peerSecrets{
		Token:       derived.DeviceToken,
		RelayKey:    derived.RelayKeyB64,
		RelayAccess: payload.A,
	}); err != nil {
		return PeerView{}, err
	}
	s.ensureWorker(rec.ID)
	if w := s.workerFor(rec.ID); w != nil {
		w.nudgeReconnect()
	}
	s.emitChanged()
	return s.viewOf(rec.ID), nil
}

// ListSSHHosts parses ~/.ssh/config for concrete host aliases without reading private keys.
func (s *Service) ListSSHHosts() []SSHHostItem {
	hosts := sshremote.ListConfigHosts(s.opts.HomeDir)
	out := make([]SSHHostItem, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, SSHHostItem{
			Alias:        h.Alias,
			HostName:     h.HostName,
			User:         h.User,
			Port:         h.Port,
			IdentityFile: h.IdentityFile,
		})
	}
	return out
}

func validateSSHField(field, val string, allowSpaces bool) error {
	if val == "" {
		return nil
	}
	if strings.HasPrefix(val, "-") {
		return &contract.Error{Code: "BAD_INPUT", Message: fmt.Sprintf("invalid ssh %s: must not start with '-'", field)}
	}
	for _, r := range val {
		if r < 0x20 || r == 0x7f || (!allowSpaces && unicode.IsSpace(r)) {
			return &contract.Error{Code: "BAD_INPUT", Message: fmt.Sprintf("invalid ssh %s", field)}
		}
	}
	return nil
}

// PairViaSSH runs `nomi-daemon pair --stdin` over system ssh, exchanging all secrets
// strictly over stdin/stdout JSON (never on the command line).
func (s *Service) PairViaSSH(parent context.Context, in SSHPairInput, onProgress func(PairProgress)) (PeerView, error) {
	ctx, done := s.beginPairCtx(parent)
	defer done()
	report := func(stage, msg string) {
		if onProgress != nil {
			onProgress(PairProgress{Stage: stage, Message: msg})
		}
	}
	configAlias := strings.TrimSpace(in.ConfigAlias)
	host := strings.TrimSpace(in.Host)
	user := strings.TrimSpace(in.User)
	keyPath := strings.TrimSpace(in.KeyPath)
	if err := validateSSHField("configAlias", configAlias, false); err != nil {
		return PeerView{}, err
	}
	if err := validateSSHField("host", host, false); err != nil {
		return PeerView{}, err
	}
	if err := validateSSHField("user", user, false); err != nil {
		return PeerView{}, err
	}
	if err := validateSSHField("keyPath", keyPath, true); err != nil {
		return PeerView{}, err
	}
	if in.Port < 0 || in.Port > 65535 {
		return PeerView{}, &contract.Error{Code: "BAD_INPUT", Message: "invalid ssh port"}
	}
	target := configAlias
	if target == "" {
		target = host
	}
	if target == "" {
		return PeerView{}, &contract.Error{Code: "BAD_INPUT", Message: "ssh host is required"}
	}
	args := []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=15"}
	if in.Port > 0 && configAlias == "" {
		args = append(args, "-p", strconv.Itoa(in.Port))
	}
	if keyPath != "" {
		args = append(args, "-i", keyPath)
	}
	dest := target
	if user != "" && configAlias == "" && !strings.Contains(target, "@") {
		dest = user + "@" + target
	}
	if err := validateSSHField("destination", dest, false); err != nil {
		return PeerView{}, err
	}
	args = append(args, "--", dest, "nomi-daemon", "pair", "--stdin")

	req := mobilecp.SSHPairRequest{
		ClientName: s.opts.LocalHostname,
		Scopes:     staticlink.NormalizeScopes(in.Scopes),
		SyncRelay:  in.SyncRelay,
	}
	if s.opts.LocalRelay != nil {
		req.ClientTLSPin = s.opts.LocalRelay.TLSPin()
		if in.SyncRelay {
			_, url, secret := s.opts.LocalRelay.RelayConfigSnapshot()
			req.RelayURL = url
			req.RelayAccess = secret
		}
	}
	stdinJSON, err := json.Marshal(req)
	if err != nil {
		return PeerView{}, err
	}
	report("connecting", "Connecting via SSH and requesting credentials")
	runner := s.opts.SSHRunner
	if runner == nil {
		runner = defaultSSHRunner
	}
	stdout, stderr, err := runner(ctx, args, append(stdinJSON, '\n'))
	if err != nil {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = err.Error()
		}
		return PeerView{}, &contract.Error{Code: "UNAVAILABLE", Message: "SSH pairing failed: " + msg}
	}
	report("verifying", "Verifying host identity and storing credentials")
	var resp mobilecp.SSHPairResponse
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &resp); err != nil || resp.DeviceID == "" || resp.DeviceToken == "" {
		return PeerView{}, &contract.Error{Code: "INTERNAL", Message: "invalid pairing response from remote daemon"}
	}
	if s.opts.LocalRelay != nil && resp.TLSPin != "" && resp.TLSPin == s.opts.LocalRelay.TLSPin() {
		return PeerView{}, &contract.Error{Code: "BAD_INPUT", Message: "cannot pair with this same computer"}
	}
	label := strings.TrimSpace(in.Name)
	if label == "" {
		label = firstNonEmpty(resp.Hostname, target)
	}
	rec := PeerRecord{
		ID:             resp.DeviceID,
		Name:           label,
		Hostname:       resp.Hostname,
		RelayMailbox:   resp.RelayMailbox,
		RelayURL:       resp.RelayURL,
		HasRelayAccess: resp.RelayAccess != "",
		LANAddresses:   resp.LANAddresses,
		LANPort:        resp.Port,
		TLSPin:         resp.TLSPin,
		Scopes:         resp.Scopes,
	}
	if err := s.store.upsert(rec, &peerSecrets{
		Token:       resp.DeviceToken,
		RelayKey:    resp.RelayKey,
		RelayAccess: resp.RelayAccess,
	}); err != nil {
		return PeerView{}, err
	}
	report("ready", "Credentials saved; establishing connection")
	s.ensureWorker(rec.ID)
	s.emitChanged()
	return s.viewOf(rec.ID), nil
}

func defaultSSHRunner(ctx context.Context, args []string, stdin []byte) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdin = bytes.NewReader(stdin)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return outBuf.Bytes(), errBuf.Bytes(), err
}

// PairViaPayload parses a nomi-pair://v1#... or nomi-phone://pair#... one-time pairing URI
// and completes pairing directly (with fallback to the one-time relay pairing mailbox).
func (s *Service) PairViaPayload(parent context.Context, rawURL, nameOverride string) (PeerView, error) {
	ctx, done := s.beginPairCtx(parent)
	defer done()
	p, err := decodePairURI(rawURL)
	if err != nil {
		return PeerView{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
	}
	pin := ""
	if p.TLS != nil {
		pin = p.TLS.SPKISHA256
	}
	if s.opts.LocalRelay != nil && pin != "" && pin == s.opts.LocalRelay.TLSPin() {
		return PeerView{}, &contract.Error{Code: "BAD_INPUT", Message: "cannot pair with this same computer"}
	}
	clientName := firstNonEmpty(s.opts.LocalHostname, "desktop")
	var res mobilecp.PairResult
	if p.Host != "" && p.Port > 0 && pin != "" {
		res, err = pairDirect(ctx, p.Host, p.Port, pin, p.Secret, clientName)
	} else {
		err = errors.New("no direct address in pairing link")
	}
	if err != nil && p.Relay != nil && p.Relay.URL != "" {
		res, err = pairOverRelay(ctx, p.Relay.URL, p.Relay.Access, p.Secret, clientName)
	}
	if err != nil {
		return PeerView{}, &contract.Error{Code: "UNAVAILABLE", Message: "pairing failed: " + err.Error()}
	}
	label := strings.TrimSpace(nameOverride)
	if label == "" {
		label = firstNonEmpty(p.Hostname, p.Host)
	}
	relayURL, relayAccess := "", ""
	if p.Relay != nil {
		relayURL, relayAccess = p.Relay.URL, p.Relay.Access
	}
	rec := PeerRecord{
		ID:             res.Device.ID,
		Name:           firstNonEmpty(label, res.Device.ID),
		Hostname:       p.Hostname,
		RelayMailbox:   res.Relay.Mailbox,
		RelayURL:       relayURL,
		HasRelayAccess: relayAccess != "",
		LANAddresses:   nonEmptySlice(p.Host),
		LANPort:        p.Port,
		TLSPin:         pin,
		Scopes:         []string{"control"},
	}
	if err := s.store.upsert(rec, &peerSecrets{
		Token:       res.Token,
		RelayKey:    res.Relay.Key,
		RelayAccess: relayAccess,
	}); err != nil {
		return PeerView{}, err
	}
	s.ensureWorker(rec.ID)
	s.emitChanged()
	return s.viewOf(rec.ID), nil
}

// PairViaShortCode requires LAN mDNS discovery; returns a clear error until discovered.
func (s *Service) PairViaShortCode(_ context.Context, code, _ string) (PeerView, error) {
	clean := strings.TrimSpace(strings.ReplaceAll(code, "-", ""))
	if len(clean) != 8 {
		return PeerView{}, &contract.Error{Code: "BAD_INPUT", Message: "short code must be 8 characters (XXXX-XXXX)"}
	}
	return PeerView{}, &contract.Error{Code: "UNAVAILABLE", Message: "short-code pairing requires the target desktop on the same LAN; use a static link or SSH for remote servers"}
}

// ListRemoteDirs queries workspace.dirs on the specified (or currently active) remote host.
func (s *Service) ListRemoteDirs(ctx context.Context, peerID, dirPath string) (ListDirsOutput, error) {
	if peerID == "" {
		peerID, _ = s.ActiveHost()
	}
	if peerID == "" || peerID == contract.LocalHostID {
		return ListDirsOutput{}, &contract.Error{Code: "BAD_INPUT", Message: "no active remote host"}
	}
	w := s.workerFor(peerID)
	if w == nil {
		return ListDirsOutput{OK: false, Error: "remote host is offline", Entries: []DirEntry{}}, nil
	}
	params := map[string]any{}
	if strings.TrimSpace(dirPath) != "" {
		params["path"] = strings.TrimSpace(dirPath)
	}
	raw, err := w.callControl(ctx, "workspace.dirs", params)
	if err != nil {
		return ListDirsOutput{OK: false, Error: err.Error(), Entries: []DirEntry{}}, nil
	}
	var out ListDirsOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return ListDirsOutput{OK: false, Error: err.Error(), Entries: []DirEntry{}}, nil
	}
	if out.Entries == nil {
		out.Entries = []DirEntry{}
	}
	return out, nil
}

func (s *Service) viewOf(id string) PeerView {
	for _, p := range s.State().Peers {
		if p.ID == id {
			return p
		}
	}
	return PeerView{}
}

func decodePairURI(raw string) (mobilecp.PairPayload, error) {
	s := strings.TrimSpace(raw)
	var frag string
	switch {
	case strings.HasPrefix(s, "nomi-pair://v1#"):
		frag = strings.TrimPrefix(s, "nomi-pair://v1#")
	case strings.HasPrefix(s, "nomi-phone://pair#"):
		frag = strings.TrimPrefix(s, "nomi-phone://pair#")
	default:
		return mobilecp.PairPayload{}, errors.New("unsupported pairing link scheme")
	}
	b, err := base64.RawURLEncoding.DecodeString(frag)
	if err != nil {
		return mobilecp.PairPayload{}, errors.New("invalid base64url pairing payload")
	}
	var p mobilecp.PairPayload
	if err := json.Unmarshal(b, &p); err != nil || p.Secret == "" {
		return mobilecp.PairPayload{}, errors.New("invalid pairing payload")
	}
	return p, nil
}

func pairDirect(ctx context.Context, host string, port int, pin, secret, name string) (mobilecp.PairResult, error) {
	if mobilecp.NormalizePin(pin) == "" {
		return mobilecp.PairResult{}, errors.New("invalid TLS pin")
	}
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	addr := fmt.Sprintf("wss://%s:%d/", host, port)
	ws, _, err := websocket.Dial(dctx, addr, &websocket.DialOptions{
		Subprotocols:    []string{mobilecp.Protocol},
		HTTPClient:      &http.Client{Transport: &http.Transport{TLSClientConfig: mobilecp.PinnedTLSConfig(pin)}},
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		return mobilecp.PairResult{}, err
	}
	defer ws.CloseNow()
	req, _ := json.Marshal(map[string]any{"v": 1, "id": "pair", "method": "pair.complete", "params": map[string]any{"secret": secret, "name": name}})
	if err := ws.Write(dctx, websocket.MessageText, req); err != nil {
		return mobilecp.PairResult{}, err
	}
	_, data, err := ws.Read(dctx)
	if err != nil {
		return mobilecp.PairResult{}, err
	}
	return parsePairResult(data)
}

func pairOverRelay(ctx context.Context, relayURL, access, secret, name string) (mobilecp.PairResult, error) {
	key, err := relaycrypto.DerivePairingKey(secret)
	if err != nil {
		return mobilecp.PairResult{}, err
	}
	mailbox, auth, err := relaycrypto.Derive(key)
	if err != nil {
		return mobilecp.PairResult{}, err
	}
	protos := []string{
		mobilecprelay.Protocol,
		"nomi-relay-role." + string(mobilecprelay.RolePhone),
		"nomi-relay-auth." + auth,
	}
	if access != "" {
		protos = append(protos, "nomi-relay-access."+access)
	}
	dctx, cancel := context.WithTimeout(ctx, relayDialTimeout)
	defer cancel()
	ws, _, err := websocket.Dial(dctx, strings.TrimRight(relayURL, "/")+mobilecprelay.PathPrefix+mailbox, &websocket.DialOptions{
		Subprotocols:    protos,
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		return mobilecp.PairResult{}, err
	}
	defer ws.CloseNow()
	pFrame, pSalt, err := relaycrypto.NewHandshake(relaycrypto.RolePhone)
	if err != nil {
		return mobilecp.PairResult{}, err
	}
	if err := ws.Write(dctx, websocket.MessageBinary, pFrame); err != nil {
		return mobilecp.PairResult{}, err
	}
	typ, dFrame, err := ws.Read(dctx)
	if err != nil || typ != websocket.MessageBinary || !relaycrypto.IsHandshake(dFrame) {
		return mobilecp.PairResult{}, errors.New("relay pairing handshake failed")
	}
	role, dSalt, err := relaycrypto.ParseHandshake(dFrame)
	if err != nil || role != relaycrypto.RoleDesktop {
		return mobilecp.PairResult{}, errors.New("invalid host handshake")
	}
	sess, err := relaycrypto.NewSession(key, relaycrypto.RolePhone, dSalt, pSalt, mailbox)
	if err != nil {
		return mobilecp.PairResult{}, err
	}
	req, _ := json.Marshal(map[string]any{"v": 1, "id": "pair", "method": "pair.complete", "params": map[string]any{"secret": secret, "name": name}})
	if err := ws.Write(dctx, websocket.MessageBinary, sess.Seal(req)); err != nil {
		return mobilecp.PairResult{}, err
	}
	_, enc, err := ws.Read(dctx)
	if err != nil {
		return mobilecp.PairResult{}, err
	}
	plain, err := sess.Open(enc)
	if err != nil {
		return mobilecp.PairResult{}, err
	}
	return parsePairResult(plain)
}

func parsePairResult(raw []byte) (mobilecp.PairResult, error) {
	var f struct {
		Result mobilecp.PairResult    `json:"result"`
		Error  *contract.ErrorPayload `json:"error"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return mobilecp.PairResult{}, err
	}
	if f.Error != nil {
		return mobilecp.PairResult{}, errors.New(f.Error.Message)
	}
	if f.Result.Device.ID == "" || f.Result.Token == "" {
		return mobilecp.PairResult{}, errors.New("empty pairing result")
	}
	return f.Result, nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}
	return strings.TrimSpace(b)
}

func nonEmptySlice(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return []string{strings.TrimSpace(s)}
}
