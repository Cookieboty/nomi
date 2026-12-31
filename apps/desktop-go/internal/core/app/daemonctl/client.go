package daemonctl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
)

// ErrOffline is returned when no running daemon control endpoint is found.
var ErrOffline = errors.New("daemon is not running")

// Call sends one management request to the running nomi-daemon instance.
func Call(ctx context.Context, userData string, req Request) (json.RawMessage, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	var hc *http.Client
	var endpoint string
	var token string
	useUnix := false
	sockPath := filepath.Join(userData, socketFileName)
	if runtime.GOOS != "windows" && len(sockPath) <= maxUnixSocketPathLen {
		if info, statErr := os.Lstat(sockPath); statErr == nil && info.Mode()&os.ModeSocket != 0 {
			useUnix = true
		}
	}
	if useUnix {
		endpoint = "http://unix/ctl"
		hc = &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				DialContext: func(c context.Context, _, _ string) (net.Conn, error) {
					var d net.Dialer
					return d.DialContext(c, "unix", sockPath)
				},
			},
		}
	} else {
		raw, err := security.ReadPrivateFile(filepath.Join(userData, ctlJSONName))
		if err != nil {
			return nil, ErrOffline
		}
		var ep ctlEndpoint
		if err := json.Unmarshal(raw, &ep); err != nil || ep.Addr == "" {
			return nil, ErrOffline
		}
		endpoint = "http://" + ep.Addr + "/ctl"
		token = ep.Token
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if token != "" {
		httpReq.Header.Set(tokenHeader, token)
	}
	res, err := hc.Do(httpReq)
	if err != nil {
		return nil, ErrOffline
	}
	defer res.Body.Close()
	var out Response
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, err
	}
	if !out.OK {
		return nil, errors.New(out.Error)
	}
	return out.Data, nil
}
