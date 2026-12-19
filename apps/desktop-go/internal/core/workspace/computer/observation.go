package computer

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	// ObservationTTL bounds how long a pixel observation stays valid for click_xy.
	ObservationTTL  = 60 * time.Second
	maxObservations = 32
	boundsTolerance = 12.0
)

// ObservedWindow captures a visible window's identity and bounds at observation time.
type ObservedWindow struct {
	ID       string `json:"id,omitempty"`
	App      string `json:"app,omitempty"`
	BundleID string `json:"bundleId,omitempty"`
	Bounds   Bounds `json:"bounds"`
	Focused  bool   `json:"focused,omitempty"`
}

// PixelObservation binds a screenshot/locate call to a specific app identity,
// window ID, geometry rectangle, and expiry timestamp so computer_click_xy never clicks blindly.
type PixelObservation struct {
	ID         string           `json:"observationId"`
	App        string           `json:"app,omitempty"`
	BundleID   string           `json:"bundleId,omitempty"`
	Sandbox    string           `json:"sandbox,omitempty"`
	WindowID   string           `json:"windowId,omitempty"`
	Bounds     Bounds           `json:"bounds,omitempty"`
	HasBounds  bool             `json:"hasBounds,omitempty"`
	FullScreen bool             `json:"fullScreen,omitempty"`
	Windows    []ObservedWindow `json:"windows,omitempty"`
	CreatedAt  int64            `json:"createdAt"`
	ExpiresAt  int64            `json:"expiresAt"`
}

func (s *Service) now() time.Time {
	if s != nil && s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

func (s *Service) visibleWindows(ctx context.Context, app string) ([]ObservedWindow, bool) {
	args := []string{"list-windows"}
	if strings.TrimSpace(app) != "" {
		args = append(args, "--app", app)
	}
	data, err := s.call(ctx, 0, "", args...)
	if err != nil {
		return nil, false
	}
	var ws []struct {
		ID        any    `json:"id"`
		App       string `json:"app_name"`
		BundleID  string `json:"bundle_id"`
		Bounds    Bounds `json:"bounds"`
		Focused   bool   `json:"is_focused"`
		Visible   *bool  `json:"visible"`
		Minimized bool   `json:"minimized"`
	}
	if json.Unmarshal(data, &ws) != nil {
		return nil, false
	}
	out := make([]ObservedWindow, 0, len(ws))
	for _, w := range ws {
		if w.Minimized || (w.Visible != nil && !*w.Visible) || w.Bounds.Width <= 0 || w.Bounds.Height <= 0 {
			continue
		}
		id := ""
		if w.ID != nil {
			id = fmt.Sprint(w.ID)
		}
		out = append(out, ObservedWindow{
			ID:       id,
			App:      w.App,
			BundleID: w.BundleID,
			Bounds:   w.Bounds,
			Focused:  w.Focused,
		})
	}
	return out, true
}

func primaryWindow(ws []ObservedWindow) (winID string, b Bounds, ok bool) {
	var bestID string
	best, found := Bounds{}, false
	for _, w := range ws {
		if w.Focused {
			return w.ID, w.Bounds, true
		}
		if !found || w.Bounds.Width*w.Bounds.Height > best.Width*best.Height {
			bestID, best, found = w.ID, w.Bounds, true
		}
	}
	return bestID, best, found
}

func (s *Service) windowSnapshot(ctx context.Context, app string) (winID string, b Bounds, ok bool) {
	ws, ok := s.visibleWindows(ctx, app)
	if !ok {
		return "", Bounds{}, false
	}
	return primaryWindow(ws)
}

// RecordObservation captures the current target app/window geometry and returns
// a bounded-TTL observation token for subsequent computer_click_xy verification.
func (s *Service) RecordObservation(ctx context.Context, app string) PixelObservation {
	now := s.now()
	obs := PixelObservation{
		App:        strings.TrimSpace(app),
		Sandbox:    s.effectiveSandbox(ctx),
		FullScreen: strings.TrimSpace(app) == "",
		CreatedAt:  now.UnixMilli(),
		ExpiresAt:  now.Add(ObservationTTL).UnixMilli(),
	}
	if obs.App != "" {
		if bundle, err := s.identify(ctx, obs.App); err == nil {
			obs.BundleID = bundle
		}
		if winID, bounds, ok := s.windowSnapshot(ctx, obs.App); ok {
			obs.WindowID = winID
			obs.Bounds = bounds
			obs.HasBounds = true
		}
	} else {
		if wins, ok := s.visibleWindows(ctx, ""); ok {
			obs.Windows = wins
			if winID, bounds, pok := primaryWindow(wins); pok {
				obs.WindowID = winID
				obs.Bounds = bounds
				obs.HasBounds = true
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.obs == nil {
		s.obs = map[string]PixelObservation{}
	}
	s.obsSeq++
	obs.ID = fmt.Sprintf("obs_%d", s.obsSeq)
	s.obs[obs.ID] = obs
	s.obsOrder = append(s.obsOrder, obs.ID)
	for len(s.obsOrder) > maxObservations {
		old := s.obsOrder[0]
		s.obsOrder = s.obsOrder[1:]
		delete(s.obs, old)
	}
	return obs
}

func boundsMoved(a, b Bounds, tol float64) bool {
	return math.Abs(a.X-b.X) > tol ||
		math.Abs(a.Y-b.Y) > tol ||
		math.Abs(a.Width-b.Width) > tol ||
		math.Abs(a.Height-b.Height) > tol
}

func pointInBounds(x, y int, b Bounds) bool {
	px, py := float64(x), float64(y)
	return px >= b.X-1 && py >= b.Y-1 && px <= b.X+b.Width+1 && py <= b.Y+b.Height+1
}

// VerifyObservation checks that obsID exists, is unexpired, matches the current
// app identity and window geometry, and contains (x, y) within the observed bounds.
func (s *Service) VerifyObservation(ctx context.Context, obsID string, x, y int) error {
	obsID = strings.TrimSpace(obsID)
	s.mu.Lock()
	obs, ok := s.obs[obsID]
	s.mu.Unlock()
	if !ok {
		return errf("STALE_OBSERVATION", "未知或已淘汰的 observationId %s：请重新调用 computer_screenshot 或 computer_locate", obsID)
	}
	if s.now().UnixMilli() > obs.ExpiresAt {
		return errf("STALE_OBSERVATION", "观测 %s 已过期：请重新调用 computer_screenshot 或 computer_locate 后再点击", obsID)
	}
	if obs.Sandbox != s.effectiveSandbox(ctx) {
		return errf("STALE_OBSERVATION", "观测 %s 来自不同的桌面或沙箱，请重新观测后再点击", obsID)
	}
	if obs.App != "" {
		b, err := s.identify(ctx, obs.App)
		if err != nil {
			return err
		}
		if obs.BundleID != "" && b != "" && !strings.EqualFold(obs.BundleID, b) {
			return errf("STALE_OBSERVATION", "目标应用「%s」身份已变化，请重新观测后再点击", obs.App)
		}
		if !obs.HasBounds {
			return errf("STALE_OBSERVATION", "「%s」目标窗口几何信息不可用，请重新观测后再点击", obs.App)
		}
		winID, cur, wok := s.windowSnapshot(ctx, obs.App)
		if !wok {
			return errf("STALE_OBSERVATION", "「%s」当前没有可见窗口，请重新观测后再点击", obs.App)
		}
		if obs.WindowID != "" && winID != "" && obs.WindowID != winID {
			return errf("STALE_OBSERVATION", "「%s」目标窗口已切换，请重新观测后再点击", obs.App)
		}
		if boundsMoved(obs.Bounds, cur, boundsTolerance) {
			return errf("STALE_OBSERVATION", "「%s」窗口位置或大小已变化，请重新观测后再点击", obs.App)
		}
		if !pointInBounds(x, y, cur) {
			return errf("STALE_OBSERVATION", "点击坐标 (%d, %d) 不在「%s」当前窗口范围内，请重新观测", x, y, obs.App)
		}
		return nil
	}
	if obs.FullScreen {
		if !obs.HasBounds || len(obs.Windows) == 0 {
			return errf("STALE_OBSERVATION", "屏幕窗口列表不可用，请重新调用 computer_screenshot 或 computer_locate 后再点击")
		}
		curWins, wok := s.visibleWindows(ctx, "")
		winID, cur, pok := primaryWindow(curWins)
		if !wok || !pok || (obs.WindowID != "" && winID != "" && obs.WindowID != winID) || boundsMoved(obs.Bounds, cur, boundsTolerance) {
			return errf("STALE_OBSERVATION", "屏幕前台窗口已变化，请重新调用 computer_screenshot 或 computer_locate 后再点击")
		}
		if len(obs.Windows) > 0 {
			var obsHits, curHits []ObservedWindow
			for _, w := range obs.Windows {
				if pointInBounds(x, y, w.Bounds) {
					obsHits = append(obsHits, w)
				}
			}
			for _, w := range curWins {
				if pointInBounds(x, y, w.Bounds) {
					curHits = append(curHits, w)
				}
			}
			if len(obsHits) == 0 || len(curHits) == 0 || len(obsHits) != len(curHits) {
				return errf("STALE_OBSERVATION", "点击坐标 (%d, %d) 所在窗口已变化，请重新调用 computer_screenshot 或 computer_locate 后再点击", x, y)
			}
			for i := range obsHits {
				a, b := obsHits[i], curHits[i]
				if (a.ID != "" && b.ID != "" && a.ID != b.ID) ||
					(a.BundleID != "" && b.BundleID != "" && !strings.EqualFold(a.BundleID, b.BundleID)) ||
					((a.App != "" || b.App != "") && !strings.EqualFold(a.App, b.App)) ||
					boundsMoved(a.Bounds, b.Bounds, boundsTolerance) {
					return errf("STALE_OBSERVATION", "点击坐标 (%d, %d) 所在窗口已变化，请重新调用 computer_screenshot 或 computer_locate 后再点击", x, y)
				}
			}
		}
	}
	return nil
}
