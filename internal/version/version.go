// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.
//
// This program is distributed in the hope that it will be useful, but WITHOUT
// ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for
// more details.
//
// You should have received a copy of the GNU General Public License along with
// this program. If not, see <https://www.gnu.org/licenses/gpl-3.0.html>.

package version

import "strings"

const Name = "Cthulhu"

const Version = "2026.11.07"
const Channel = "testing"

var Build = Version

func String() string {
	return Name + " screen reader version " + Build + "-" + Channel
}

func Details(atspiVersion, sessionType, sessionDesktop, wineVersion string) string {
	details := String() + ", AT-SPI2 version: " + atspiVersion
	session := strings.TrimSpace(sessionType + " " + sessionDesktop)
	if session != "" {
		details += ", Session: " + session
	}
	if wineVersion != "" {
		details += ", wine-access " + wineVersion
	}
	return details
}
