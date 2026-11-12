// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

// Package emoji adapts the shared catalog to Cthulhu's internal UI form.
package emoji

import (
	"sort"

	"git.stormux.org/storm/cthulhu/internal/interaction"
	commonemoji "git.stormux.org/storm/screenreader-common/emoji"
)

const MenuTitle = "Emoji Menu"

// NewSession builds a private picker with independent category searches.
func NewSession(copyChecked bool) (*interaction.Session, error) {
	sharedCategories := commonemoji.Categories()
	tabs := make([]interaction.GridTab, 1, len(sharedCategories)+1)
	tabs[0] = interaction.GridTab{ID: "all", Label: "All"}
	var all []interaction.Item
	for _, category := range sharedCategories {
		items := make([]interaction.Item, len(category.Entries))
		for index, entry := range category.Entries {
			items[index] = interaction.Item{ID: entry.ID, Label: entry.Label}
		}
		all = append(all, items...)
		tabs = append(tabs, interaction.GridTab{ID: category.ID, Label: category.Label, Items: items})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Label < all[j].Label })
	tabs[0].Items = all
	return interaction.NewGridSession(MenuTitle, tabs, 6, interaction.Element{ID: "copy", Label: "Copy selected emoji to clipboard", Kind: interaction.CheckBox, Checked: copyChecked})
}
