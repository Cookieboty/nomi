package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type apiClient struct {
	baseURL string
	http    *http.Client
}

func newAPIClient(baseURL string, httpClient *http.Client) *apiClient {
	hc := httpClient
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &apiClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    hc,
	}
}

type tokenResponse struct {
	AccessToken  string       `json:"access_token"`
	RefreshToken string       `json:"refresh_token"`
	ExpiresAt    int64        `json:"expires_at"`
	DeviceID     string       `json:"device_id"`
	User         *UserProfile `json:"user"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func (c *apiClient) postJSON(ctx context.Context, path string, body any, bearer string, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	return c.doJSON(req, out)
}

func (c *apiClient) doJSON(req *http.Request, out any) error {
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	data, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if out == nil || len(data) == 0 {
			return nil
		}
		return json.Unmarshal(data, out)
	}
	var e errorResponse
	_ = json.Unmarshal(data, &e)
	if res.StatusCode == http.StatusUnauthorized ||
		(res.StatusCode == http.StatusBadRequest && (e.Error == "invalid_grant" || e.Error == "unauthorized" || e.Error == "session_revoked")) {
		return fmt.Errorf("%w: %s", ErrSessionRevoked, e.Error)
	}
	if e.Error != "" {
		return fmt.Errorf("account api %d: %s", res.StatusCode, e.Error)
	}
	return fmt.Errorf("account api status %d", res.StatusCode)
}

type deviceMeta struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Platform   string `json:"platform"`
	AppVersion string `json:"appVersion,omitempty"`
}

func (c *apiClient) exchangeCode(ctx context.Context, code, verifier, redirectURI string, meta deviceMeta) (tokenResponse, error) {
	var out tokenResponse
	err := c.postJSON(ctx, "/api/oauth/token", map[string]any{
		"grant_type":    "authorization_code",
		"code":          code,
		"code_verifier": verifier,
		"client_id":     desktopClientID,
		"redirect_uri":  redirectURI,
		"device":        meta,
	}, "", &out)
	if err != nil {
		return tokenResponse{}, err
	}
	if out.AccessToken == "" || out.RefreshToken == "" || out.User == nil {
		return tokenResponse{}, errors.New("account token response missing required fields")
	}
	return out, nil
}

func (c *apiClient) refresh(ctx context.Context, refreshToken string, meta deviceMeta) (tokenResponse, error) {
	var out tokenResponse
	err := c.postJSON(ctx, "/api/oauth/refresh", map[string]any{
		"grant_type":    "refresh_token",
		"refresh_token": refreshToken,
		"device": map[string]string{
			"name":       meta.Name,
			"appVersion": meta.AppVersion,
		},
	}, "", &out)
	if err != nil {
		return tokenResponse{}, err
	}
	if out.AccessToken == "" || out.RefreshToken == "" {
		return tokenResponse{}, errors.New("account refresh response missing tokens")
	}
	return out, nil
}

func (c *apiClient) revokeToken(ctx context.Context, refreshToken string) error {
	return c.postJSON(ctx, "/api/oauth/revoke", map[string]any{
		"refresh_token": refreshToken,
	}, "", nil)
}

func (c *apiClient) fetchMe(ctx context.Context, accessToken string) (*UserProfile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/auth/me", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	var out struct {
		Authenticated bool         `json:"authenticated"`
		User          *UserProfile `json:"user"`
	}
	if err := c.doJSON(req, &out); err != nil {
		return nil, err
	}
	if !out.Authenticated || out.User == nil {
		return nil, ErrSessionRevoked
	}
	return out.User, nil
}

func (c *apiClient) listDevices(ctx context.Context, accessToken string) ([]DeviceView, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/auth/devices", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	var out struct {
		CurrentDeviceID string       `json:"currentDeviceId"`
		Devices         []DeviceView `json:"devices"`
	}
	if err := c.doJSON(req, &out); err != nil {
		return nil, err
	}
	for i := range out.Devices {
		out.Devices[i].Current = out.CurrentDeviceID != "" && out.Devices[i].ID == out.CurrentDeviceID
	}
	return out.Devices, nil
}

func (c *apiClient) revokeDevice(ctx context.Context, accessToken, deviceID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+"/api/auth/devices/"+url.PathEscape(deviceID), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	return c.doJSON(req, nil)
}
