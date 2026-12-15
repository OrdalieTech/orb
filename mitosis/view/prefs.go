package view

import "slices"

// ClientPrefs holds flat, portable UI preferences shared across Orb clients (inspired by
// Ghostty's flat config discipline) without touching pi-compatible agent kernel files.
type ClientPrefs struct {
	Theme          string   `json:"theme,omitempty"`           // "auto" | "light" | "dark"
	FontScale      float64  `json:"font_scale,omitempty"`      // 0.75..1.6 (0 = default 1.0)
	AutoUpdate     *bool    `json:"auto_update,omitempty"`     // automatic update opt-in
	UnfocusedDim   *float64 `json:"unfocused_dim,omitempty"`   // 0.50..1.0 (nil = default 0.84)
	HiddenPeers    []string `json:"hidden_peers,omitempty"`    // peer IDs hidden on Home
	DismissedVer   string   `json:"dismissed_ver,omitempty"`   // snoozed release version
	DismissedUntil int64    `json:"dismissed_until,omitempty"` // unix seconds snooze expiry
	NavMode        string   `json:"nav_mode,omitempty"`        // "" | "topbar" | "sidebar"
	SidebarSide    string   `json:"sidebar_side,omitempty"`    // "" | "left" | "right"
	SidebarWidth   int      `json:"sidebar_width,omitempty"`   // 190..360 (0 = default 252)
	SidebarRecent  *bool    `json:"sidebar_recent,omitempty"`  // nil = default true
}

// DefaultUnfocusedDim is the default opacity applied to unfocused panes inside a split
// workspace (Ghostty's unfocused-split-opacity analogue, subtle enough for prose + code).
const DefaultUnfocusedDim = 0.84

// Normalize clamps preferences to safe bounds so no client can render an unusable surface.
func (p ClientPrefs) Normalize() ClientPrefs {
	switch p.Theme {
	case "", "auto", "light", "dark":
	default:
		p.Theme = "auto"
	}
	if p.FontScale != 0 {
		p.FontScale = min(max(p.FontScale, 0.75), 1.6)
	}
	if p.UnfocusedDim != nil {
		v := min(max(*p.UnfocusedDim, 0.50), 1.0)
		p.UnfocusedDim = &v
	}
	if len(p.HiddenPeers) > 1 {
		dedup := make([]string, 0, len(p.HiddenPeers))
		for _, id := range p.HiddenPeers {
			if id != "" && !slices.Contains(dedup, id) {
				dedup = append(dedup, id)
			}
		}
		p.HiddenPeers = dedup
	}
	switch p.NavMode {
	case "", "topbar", "sidebar":
	default:
		p.NavMode = "topbar"
	}
	switch p.SidebarSide {
	case "", "left", "right":
	default:
		p.SidebarSide = "left"
	}
	if p.SidebarWidth != 0 {
		p.SidebarWidth = min(max(p.SidebarWidth, 190), 360)
	}
	return p
}

// Merge applies any non-nil fields from patch onto p and normalizes the result.
func (p ClientPrefs) Merge(patch ClientPrefsPatch) ClientPrefs {
	if patch.Theme != nil {
		p.Theme = *patch.Theme
	}
	if patch.FontScale != nil {
		p.FontScale = *patch.FontScale
	}
	if patch.AutoUpdate != nil {
		v := *patch.AutoUpdate
		p.AutoUpdate = &v
	}
	if patch.UnfocusedDim != nil {
		v := *patch.UnfocusedDim
		p.UnfocusedDim = &v
	}
	if patch.HiddenPeers != nil {
		p.HiddenPeers = append([]string(nil), (*patch.HiddenPeers)...)
	}
	if patch.DismissedVer != nil {
		p.DismissedVer = *patch.DismissedVer
	}
	if patch.DismissedUntil != nil {
		p.DismissedUntil = *patch.DismissedUntil
	}
	if patch.NavMode != nil {
		p.NavMode = *patch.NavMode
	}
	if patch.SidebarSide != nil {
		p.SidebarSide = *patch.SidebarSide
	}
	if patch.SidebarWidth != nil {
		p.SidebarWidth = *patch.SidebarWidth
	}
	if patch.SidebarRecent != nil {
		v := *patch.SidebarRecent
		p.SidebarRecent = &v
	}
	return p.Normalize()
}

// ClientPrefsPatch carries partial preference updates sent via the "prefs.set" intent.
type ClientPrefsPatch struct {
	Theme          *string   `json:"theme,omitempty"`
	FontScale      *float64  `json:"font_scale,omitempty"`
	AutoUpdate     *bool     `json:"auto_update,omitempty"`
	UnfocusedDim   *float64  `json:"unfocused_dim,omitempty"`
	HiddenPeers    *[]string `json:"hidden_peers,omitempty"`
	DismissedVer   *string   `json:"dismissed_ver,omitempty"`
	DismissedUntil *int64    `json:"dismissed_until,omitempty"`
	NavMode        *string   `json:"nav_mode,omitempty"`
	SidebarSide    *string   `json:"sidebar_side,omitempty"`
	SidebarWidth   *int      `json:"sidebar_width,omitempty"`
	SidebarRecent  *bool     `json:"sidebar_recent,omitempty"`
}
