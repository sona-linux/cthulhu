// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

// ManagementRequest is the internal Preferences contract. Mutations persist
// immediately, independently of the reader's speech/settings draft.
type ManagementRequest struct {
	Action           string // list, settings, add/update/remove/enable/disable/retry, repository-add/refresh/remove, file-install(-enable)
	ID               string
	DisableConflicts []string `json:",omitempty"` // Exactly the installed conflicts approved for disabling.
	Entry            *Entry   // Required only for add/update; ID must match.
	URL              string   // Repository origin for repository-add/refresh/remove.
	Path             string   `json:",omitempty"` // Package file for file-install; ID is its reviewed manifest ID.
	SHA256           string   `json:",omitempty"` // Reviewed digest of Path; installation refuses any other bytes.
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
}
