package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
)

// viewerEnv carries the ViewerInfo of a detached RDP window (second process).
const viewerEnv = "PRIVSOCK_RDP_VIEWER"

// ViewerInfo describes the session shown by a detached RDP window.
type ViewerInfo struct {
	SessionID string `json:"sessionId"`
	URL       string `json:"url"`
	Title     string `json:"title"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

// Viewer is bound in every process; Info is empty in the main window.
type Viewer struct {
	info ViewerInfo
}

// Info returns the session to display when running as a detached window.
func (v *Viewer) Info() ViewerInfo { return v.info }

func viewerFromEnv() (*Viewer, bool) {
	raw := os.Getenv(viewerEnv)
	if raw == "" {
		return &Viewer{}, false
	}
	os.Unsetenv(viewerEnv)
	var info ViewerInfo
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || json.Unmarshal(data, &info) != nil || info.URL == "" {
		return &Viewer{}, false
	}
	return &Viewer{info: info}, true
}
