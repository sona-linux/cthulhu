// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/preferences"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

func (worker *preferencesWorker) manageTentacle(ctx context.Context, request preferences.Request) preferences.Response {
	response := preferences.Response{}
	if worker.choosingApplication || worker.editApp != "" || request.Application != "" {
		response.Message = "Tentacles can only be managed in global preferences."
		return response
	}
	if request.Save || request.Close || request.Cancel || request.Preview || request.Tentacle == nil {
		response.Message = "Tentacle management must be a separate request."
		return response
	}
	if request.Tentacle.Action == "settings" {
		if request.Tentacle.Entry != nil || request.Tentacle.URL != "" {
			response.Message = "Invalid tentacle settings request."
		} else if err := worker.tentacles.OpenSettings(ctx, request.Tentacle.ID); err != nil {
			response.Message = err.Error()
		} else {
			response.Accepted = true
		}
		return response
	}
	if request.Tentacle.Action != "upgrade-all" && len(request.Tentacle.Upgrades) != 0 {
		response.Message = "Invalid tentacle request."
		return response
	}
	timeout := 6 * time.Second
	if strings.HasPrefix(request.Tentacle.Action, "repository-") || strings.HasPrefix(request.Tentacle.Action, "install") || strings.HasPrefix(request.Tentacle.Action, "file-install") || request.Tentacle.Action == "upgrade" {
		timeout = 50 * time.Second
	}
	switch request.Tentacle.Action {
	case "check-updates":
		timeout = time.Duration(max(1, len(worker.tentacles.Snapshot().Repositories))) * 50 * time.Second
	case "upgrade-all":
		timeout = time.Duration(max(1, len(request.Tentacle.Upgrades))) * 50 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	switch request.Tentacle.Action {
	case "check-updates":
		response = worker.checkTentacleUpdates(ctx)
	case "automatic-checks-on", "automatic-checks-off":
		response = worker.setAutomaticTentacleChecks(request.Tentacle.Action == "automatic-checks-on")
	case "upgrade-all":
		response = worker.upgradeAllTentacles(ctx, request.Tentacle.Upgrades)
	}
	if response.Message != "" {
		snapshot := worker.tentacles.Snapshot()
		response.Tentacles = &snapshot
		return response
	}
	if err := worker.tentacles.Manage(ctx, *request.Tentacle); err != nil {
		response.Message = "Tentacle operation was not accepted: " + err.Error()
		if errors.Is(err, tentacle.ErrRegistrySync) {
			response.Accepted = true
			response.Message = "Tentacle configuration applied and saved, but durability could not be confirmed."
		}
	} else {
		response.Accepted = true
		response.Message = "Tentacle configuration saved; runtime status is shown separately."
		if request.Tentacle.Action == "list" {
			response.Message = "Tentacle status."
		}
		if request.Tentacle.Action == "retry" {
			response.Message = "Tentacle is active."
		}
		switch request.Tentacle.Action {
		case "install":
			response.Message = "Tentacle installed and saved. Enable it when you are ready."
		case "install-enable":
			response.Message = "Tentacle installed and active."
		case "file-install":
			response.Message = "Tentacle package from the file installed. Its status is shown in the table."
		case "file-install-enable":
			response.Message = "Tentacle installed from the file and active."
		case "repository-add":
			response.Message = "Repository added. Its tentacles are listed in the table."
		case "repository-remove":
			response.Message = "Repository removed. Installed tentacles and settings were retained."
		}
	}
	snapshot := worker.tentacles.Snapshot()
	response.Tentacles = &snapshot
	return response
}

func (worker *preferencesWorker) checkTentacleUpdates(ctx context.Context) preferences.Response {
	result, err := worker.tentacles.CheckForUpdates(ctx)
	if err != nil {
		return preferences.Response{Message: i18n.Format("Could not check for tentacle updates: {0}", err.Error())}
	}
	message := ""
	if result.Updates != 0 {
		message = i18n.NFormat("{0} tentacle update available.", "{0} tentacle updates available.", result.Updates, strconv.Itoa(result.Updates))
	}
	if result.Failed != 0 {
		message = strings.TrimSpace(message + " " + i18n.NFormat("Could not check {0} repository.", "Could not check {0} repositories.", result.Failed, strconv.Itoa(result.Failed)))
	}
	if message == "" {
		message = i18n.T("All tentacles are up to date.")
	}
	return preferences.Response{Accepted: true, Message: message}
}

func (worker *preferencesWorker) setAutomaticTentacleChecks(enabled bool) preferences.Response {
	if err := worker.tentacles.SetAutomaticChecks(enabled); err != nil {
		if errors.Is(err, tentacle.ErrUnavailable) || errors.Is(err, tentacle.ErrDisabled) {
			return preferences.Response{Message: err.Error()}
		}
		return preferences.Response{Accepted: true, Message: i18n.Format("The update check setting is used for this session, but it could not be saved: {0}", err.Error())}
	}
	if enabled {
		return preferences.Response{Accepted: true, Message: i18n.T("Cthulhu will check for tentacle updates automatically.")}
	}
	return preferences.Response{Accepted: true, Message: i18n.T("Automatic tentacle update checks are off.")}
}

func (worker *preferencesWorker) upgradeAllTentacles(ctx context.Context, requests []tentacle.ManagementRequest) preferences.Response {
	if len(requests) == 0 {
		return preferences.Response{Message: i18n.T("No tentacle updates were selected.")}
	}
	updated, failed := worker.tentacles.UpgradeAll(ctx, requests)
	return preferences.Response{Accepted: len(updated) != 0, Message: tentacleUpgradeSummary(len(updated), failed)}
}

// tentacleUpgradeSummary gives the result of Update all in one message.
func tentacleUpgradeSummary(updated int, failed []tentacleUpgradeFailure) string {
	message := i18n.NFormat("{0} tentacle updated.", "{0} tentacles updated.", updated, strconv.Itoa(updated))
	if len(failed) == 0 {
		return message
	}
	details := make([]string, 0, len(failed))
	for _, failure := range failed {
		details = append(details, i18n.Format("{0}, {1}", failure.Name, failure.Err.Error()))
	}
	return message + " " + i18n.NFormat("{0} failed: {1}", "{0} failed: {1}", len(failed), strconv.Itoa(len(failed)), strings.Join(details, "; "))
}
