// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import "time"

// ManagementRequest is the internal Preferences contract. Mutations persist
// immediately, independently of the reader's speech/settings draft.
type ManagementRequest struct {
	Action           string // list, settings, add/update/remove/enable/disable/retry, upgrade, upgrade-all, repository-add/refresh/remove, check-updates, check-stale, automatic-checks-on/off, file-install(-enable)
	ID               string
	DisableConflicts []string `json:",omitempty"` // Exactly the installed conflicts approved for disabling.
	Entry            *Entry   // Required only for add/update; ID must match.
	URL              string   // Repository origin for repository-add/refresh/remove.
	ReviewedRevision string   `json:",omitempty"` // Exact catalog revision reviewed for installation or upgrade.
	Path             string   `json:",omitempty"` // Package file for file-install; ID is its reviewed manifest ID.
	SHA256           string   `json:",omitempty"` // Reviewed digest of Path; installation refuses any other bytes.
	// Upgrades lists the reviewed upgrade requests of an upgrade-all request,
	// each with its own approved conflicts. They run one at a time.
	Upgrades []ManagementRequest `json:",omitempty"`
}

type EntryStatus struct {
	Entry     Entry
	State     string   // disabled, starting, active, stopping, failed, or suppressed
	Message   string   // Core-owned text, never child diagnostics or returned data.
	Shortcuts []string // Acknowledged native assignments, labelled by layout.
}

type Snapshot struct {
	Entries      []EntryStatus
	Message      string
	Suppressed   bool
	Repositories []Repository
	Updates      []AvailableUpdate
	// AutomaticChecks reports the computer-wide update check setting.
	AutomaticChecks bool
	LastCheck       time.Time
	// RepositoryErrors holds the last failed update check of a repository by
	// origin. It is shown on the page and never spoken.
	RepositoryErrors map[string]string `json:",omitempty"`
}
