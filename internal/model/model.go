// Package model defines the records shared by Steam data sources.
package model

import "time"

// Profile identifies a local data source without exposing it in JSON.
type Profile struct {
	Root    string `json:"-"`
	Account string `json:"-"`
}

type Game struct {
	AppID                 uint32     `json:"app_id"`
	Name                  string     `json:"name,omitempty"`
	Type                  string     `json:"type,omitempty"`
	Developer             string     `json:"developer,omitempty"`
	Genres                []string   `json:"genres,omitempty"`
	Installed             *bool      `json:"installed"`
	Owned                 *bool      `json:"owned"`
	PlaytimeMinutes       *int       `json:"playtime_minutes"`
	Playtime2WeeksMinutes *int       `json:"playtime_2_weeks_minutes"`
	LastPlayed            *time.Time `json:"last_played"`
	HasPlayEvidence       bool       `json:"-"`
	MachineOnly           bool       `json:"machine_only,omitempty"`
}

type AchievementSet struct {
	Total             *int          `json:"total"`
	Unlocked          *int          `json:"unlocked"`
	Complete          bool          `json:"complete"`
	Items             []Achievement `json:"items"`
	HasUnlockEvidence bool          `json:"-"`
}

type Achievement struct {
	ID          string     `json:"id"`
	Name        string     `json:"name,omitempty"`
	Description string     `json:"description,omitempty"`
	Unlocked    bool       `json:"unlocked"`
	UnlockedAt  *time.Time `json:"unlocked_at"`
}

type Screenshot struct {
	AppID      uint32     `json:"app_id"`
	TakenAt    *time.Time `json:"taken_at"`
	TimeSource string     `json:"time_source,omitempty"`
	Path       string     `json:"-"`
	IndexOnly  bool       `json:"-"`
}
