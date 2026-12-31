package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/downloadmirror"
)

const (
	marketplaceArchiveTimeout  = 120 * time.Second
	marketplaceArchiveRetryGap = 500 * time.Millisecond
)

type marketplaceClientFactory func(allowLoopback bool, timeout time.Duration) *http.Client

var defaultMarketplaceClientFactory marketplaceClientFactory = newMarketplaceHTTPClient

func downloadMarketplaceArchive(
	ctx context.Context,
	rawURL string,
	expectedSHA string,
	allowLoopback bool,
	maxBytes int64,
	clientFactory marketplaceClientFactory,
	errPrefix string,
) ([]byte, string, error) {
	if clientFactory == nil {
		clientFactory = defaultMarketplaceClientFactory
	}
	expected := strings.ToLower(strings.TrimSpace(expectedSHA))
	candidates := downloadmirror.Candidates(rawURL)
	if len(candidates) == 0 {
		return nil, "", ErrInvalidMarketplace
	}

	var lastErr error
	for i, candidate := range candidates {
		isLast := i == len(candidates)-1
		if isBlockedMarketplaceURL(candidate, allowLoopback) {
			if isLast && lastErr == nil {
				return nil, "", ErrMarketplaceBlocked
			}
			lastErr = ErrMarketplaceBlocked
			continue
		}
		maxAttempts := 1
		if isLast {
			maxAttempts = 2
		}
		for attempt := 0; attempt < maxAttempts; attempt++ {
			if ctx.Err() != nil {
				return nil, "", ctx.Err()
			}
			raw, status, err := downloadArchiveOnce(ctx, candidate, allowLoopback, maxBytes, clientFactory, errPrefix)
			if err == nil {
				sum := sha256.Sum256(raw)
				actual := hex.EncodeToString(sum[:])
				if expected != "" && actual != expected {
					lastErr = ErrChecksumMismatch
					break
				}
				return raw, actual, nil
			}
			if errors.Is(err, ErrMarketplaceBlocked) || strings.Contains(err.Error(), ErrMarketplaceBlocked.Error()) {
				return nil, "", ErrMarketplaceBlocked
			}
			if ctx.Err() != nil {
				return nil, "", ctx.Err()
			}
			lastErr = err
			if errors.Is(err, ErrTooLarge) {
				break
			}
			if status >= 400 && status < 500 {
				break
			}
			if attempt < maxAttempts-1 {
				timer := time.NewTimer(marketplaceArchiveRetryGap)
				select {
				case <-ctx.Done():
					timer.Stop()
					return nil, "", ctx.Err()
				case <-timer.C:
				}
			}
		}
	}
	return nil, "", lastErr
}

func downloadArchiveOnce(
	ctx context.Context,
	rawURL string,
	allowLoopback bool,
	maxBytes int64,
	clientFactory marketplaceClientFactory,
	errPrefix string,
) ([]byte, int, error) {
	reqCtx, cancel := context.WithTimeout(ctx, marketplaceArchiveTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	client := clientFactory(allowLoopback, marketplaceArchiveTimeout)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, fmt.Errorf("%s HTTP %d", errPrefix, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if int64(len(raw)) > maxBytes {
		return nil, resp.StatusCode, ErrTooLarge
	}
	return raw, resp.StatusCode, nil
}
