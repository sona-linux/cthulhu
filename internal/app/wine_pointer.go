// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"image"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
	"git.stormux.org/storm/cthulhu/internal/review"
	"git.stormux.org/storm/cthulhu/internal/wine"
)

// wineReviewWindow correlates the helper's geometry with the focused X11
// client and reports the translation from provider to root coordinates.
func wineReviewWindow(notice wine.ReviewFocusNotice, fg xorg.Foreground, metadata xorg.WindowTitle) (uint64, image.Point, bool) {
	if !fg.Known || fg.Window == 0 || metadata.Window != fg.Window || !metadata.Wine ||
		!metadata.Focused || !equivalentWindowTitles(metadata.Title, notice.Title) {
		return 0, image.Point{}, false
	}
	if metadata.TitleWindow == metadata.Window {
		return fg.Window, image.Point{}, wineReviewBoundsMatch(notice.Bounds, fg)
	}
	if metadata.TitleWindow == 0 || metadata.Client.Window != metadata.TitleWindow {
		return 0, image.Point{}, false
	}
	if wineReviewBoundsMatch(notice.Bounds, metadata.Client) {
		return metadata.TitleWindow, image.Point{}, true
	}
	// Older virtual desktop captures may use desktop-local coordinates.
	bounds := notice.Bounds
	if bounds.Valid() && int64(bounds.X)+int64(fg.X) == int64(metadata.Client.X) &&
		int64(bounds.Y)+int64(fg.Y) == int64(metadata.Client.Y) &&
		int64(bounds.Width) == int64(metadata.Client.Width) && int64(bounds.Height) == int64(metadata.Client.Height) {
		return metadata.TitleWindow, image.Pt(fg.X, fg.Y), true
	}
	return 0, image.Point{}, false
}

func captureWinePointerTarget(ctx context.Context, registry *wine.ReviewRegistry, interest review.Interest) (atspi.PointerTarget, error) {
	if registry == nil || !interest.HasZone || interest.Focus.BusName != interest.Object.BusName {
		return atspi.PointerTarget{}, wine.ErrReviewUnavailable
	}
	notice, ok := registry.FocusNotice(interest.Focus)
	if !ok {
		return atspi.PointerTarget{}, wine.ErrReviewUnavailable
	}
	reader := xorg.OpenForegroundReader()
	if reader == nil {
		return atspi.PointerTarget{}, xorg.ErrPointerUnavailable
	}
	defer reader.Close()
	fg := reader.Read()
	title := reader.ReadTitle(fg.Window)
	window, delta, ok := wineReviewWindow(notice, fg, title)
	if !ok {
		return atspi.PointerTarget{}, wine.ErrReviewStale
	}
	tree, err := registry.Capture(ctx, interest.Focus)
	if err != nil {
		return atspi.PointerTarget{}, err
	}
	target, err := winePointerBounds(tree, interest, notice.Bounds, fg, window, delta)
	if err != nil {
		return atspi.PointerTarget{}, err
	}
	current, ok := registry.FocusNotice(interest.Focus)
	if !ok || current != notice || reader.Read() != fg || reader.ReadTitle(fg.Window) != title {
		return atspi.PointerTarget{}, wine.ErrReviewStale
	}
	return target, ctx.Err()
}

func winePointerBounds(tree *atspi.AccessibleTree, interest review.Interest, windowBounds atspi.Rectangle,
	fg xorg.Foreground, window uint64, delta image.Point) (atspi.PointerTarget, error) {
	source, err := tree.Reference(interest.Object)
	if err != nil {
		return atspi.PointerTarget{}, err
	}
	item, err := tree.Resolve(source)
	if err != nil || !item.Visible || !item.Showing || item.Role == "password text" {
		return atspi.PointerTarget{}, wine.ErrReviewStale
	}
	geometry, err := tree.Geometry(source)
	if err != nil || !geometry.BoundsKnown {
		return atspi.PointerTarget{}, wine.ErrReviewStale
	}
	zone, ok := interest.Zone.Intersection(geometry.Bounds)
	if !ok || zone != interest.Zone {
		return atspi.PointerTarget{}, wine.ErrReviewStale
	}
	if interest.HasCharacter {
		// The helper publishes text bounds per range. Recheck the range at
		// this offset so a scrolled or relaid-out line cannot receive a click.
		text, err := tree.VisibleText(source)
		found := false
		if err == nil && text.Known {
			for _, span := range text.Ranges {
				if span.Start <= interest.Character && interest.Character < span.End && span.Bounds == zone {
					found = true
					break
				}
			}
		}
		if !found {
			return atspi.PointerTarget{}, wine.ErrReviewStale
		}
	}
	zone, ok = zone.Intersection(windowBounds)
	if !ok {
		return atspi.PointerTarget{}, wine.ErrReviewStale
	}
	x, y := int(zone.X)+delta.X, int(zone.Y)+delta.Y
	screen := image.Rect(x, y, x+int(zone.Width), y+int(zone.Height))
	screen = screen.Intersect(image.Rect(fg.X, fg.Y, fg.X+fg.Width, fg.Y+fg.Height))
	if screen.Empty() {
		return atspi.PointerTarget{}, wine.ErrReviewStale
	}
	return atspi.PointerTarget{Name: item.Name, Role: item.Role, ScreenBounds: screen,
		Foreground: atspi.ForegroundState{Client: fg}, Window: window}, nil
}
