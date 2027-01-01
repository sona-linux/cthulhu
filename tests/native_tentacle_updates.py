"""Private GTK update confirmation and keyboard workflow; no installed packages."""
import select

from native_x11 import wait_for


def update_snapshot():
    repositoryUrl = "https://example.org/tentacles"
    return {
        "Entries": [{"Entry": {
            "ID": "probe", "LocalID": "echo", "Name": "Update probe",
            "Repository": repositoryUrl, "RepositoryID": "example.source",
            "Version": "1.0", "Enabled": True, "Presentation": True,
            "SessionEvents": True, "RemoteGrants": ["remote-present"],
        }, "State": "active"}],
        "Repositories": [{"URL": repositoryUrl, "ID": "example.source", "Name": "Example", "Revision": "a" * 40,
                          "Tentacles": [{"ID": "echo", "Name": "Update probe", "Version": "1.1",
                                         "Capabilities": ["presentation", "interaction", "output-observe", "keyboard-inject"]}]}],
        "Updates": [{"ID": "probe", "LocalID": "echo", "Name": "Update probe",
                     "InstalledVersion": "1.0", "AvailableVersion": "1.1",
                     "RepositoryURL": repositoryUrl, "RepositoryID": "example.source"}],
        "AutomaticChecks": True,
    }


def check_page(pyatspi, process, window, named, walk, focus, key, request, send, initial):
    # The window opens on the Tentacles page, as the notification action asks.
    tab = next(node for node in walk(window)
               if node.name == "Tentacles" and node.getRole() == pyatspi.ROLE_PAGE_TAB)
    wait_for(lambda: tab.getState().contains(pyatspi.STATE_SELECTED), "window did not open on the Tentacles page")
    table = next(node for node in walk(window)
                 if node.name == "Tentacles" and node.getRole() == pyatspi.ROLE_TABLE)
    wait_for(lambda: any(node.name == "1.0, update 1.1 available" for node in walk(table)),
             "the row does not say an update is available")
    assert any(node.name == "active, update available" for node in walk(table)), "status cell missing update"
    status = named(initial["Message"])
    assert request()["Tentacle"]["Action"] == "check-stale", "opening the Tentacles page did not request a stale check"
    # One button installs or updates; its label follows the selected row.
    update = named("Install")
    focus(table)
    key("Home")
    wait_for(lambda: update.name == "Update to 1.1", "the button does not offer the update")
    update_all = named("Update all")
    wait_for(lambda: update.getState().contains(pyatspi.STATE_SENSITIVE), "Update to 1.1 did not enable")
    wait_for(lambda: update_all.getState().contains(pyatspi.STATE_SENSITIVE), "Update all did not enable")
    # Tab from the table reaches the update button, Update all, then Settings.
    key("Tab")
    wait_for(lambda: update.getState().contains(pyatspi.STATE_FOCUSED), "Tab did not reach Update to 1.1")
    key("Tab")
    wait_for(lambda: update_all.getState().contains(pyatspi.STATE_FOCUSED), "Tab did not reach Update all")
    key("Tab")
    wait_for(lambda: named("Settings").getState().contains(pyatspi.STATE_FOCUSED), "Update all trapped Tab")
    key("shift+Tab")
    wait_for(lambda: update_all.getState().contains(pyatspi.STATE_FOCUSED), "Shift+Tab did not reach Update all")
    key("shift+Tab")
    wait_for(lambda: update.getState().contains(pyatspi.STATE_FOCUSED), "Shift+Tab did not reach Update to 1.1")

    def dialog_with(text):
        for app in pyatspi.Registry.getDesktop(0):
            for node in app:
                if node and node.getRole() in (pyatspi.ROLE_DIALOG, pyatspi.ROLE_ALERT):
                    if any(text in (child.name or "") for child in walk(node)):
                        return node
        return None

    def confirmation():
        return dialog_with("Current capabilities:")

    def press_in(dialog, label, keyname="space"):
        button = next(node for node in walk(dialog)
                      if node.name == label and node.getRole() == pyatspi.ROLE_PUSH_BUTTON)
        focus(button)
        key(keyname)

    key("space")
    dialog = wait_for(confirmation, "keyboard activation did not open confirmation")
    message = " ".join(node.name for node in walk(dialog))
    assert "version 1.0 to version 1.1" in message, message
    assert "Current capabilities: presentation, remote-present." in message, message
    assert "Repository declares: presentation, interaction, output-observe, keyboard-inject." in message, message
    assert "type and press keys on this computer" in message, message
    assert "Each session requires local approval" in message, message
    press_in(dialog, "Cancel")
    wait_for(lambda: not confirmation(), "Cancel did not close confirmation")
    assert not select.select([process.stdout], [], [], 0.2)[0], "Cancel sent a management request"

    # The native button action uses the same path as keyboard activation.
    update.queryAction().doAction(0)
    dialog = wait_for(confirmation, "button action did not open confirmation")
    press_in(dialog, "Update", "Return")
    value = request()
    assert value["Tentacle"] == {"Action": "upgrade", "ID": "echo", "Entry": None,
                                "URL": "https://example.org/tentacles", "ReviewedRevision": "a" * 40}, value["Tentacle"]
    send(dict(initial, Message="Update accepted."))
    wait_for(lambda: update.getState().contains(pyatspi.STATE_SENSITIVE), "response left controls busy")

    # Update all asks once for the set. This update adds permissions, so it
    # also asks for that update; declining it sends nothing.
    def update_all_dialog():
        return dialog_with("Update 1 tentacle?")

    focus(update_all)
    key("space")
    dialog = wait_for(update_all_dialog, "Update all did not ask for confirmation")
    message = " ".join(node.name for node in walk(dialog))
    assert "Update probe, version 1.0 to 1.1" in message, message
    press_in(dialog, "Update all")
    wait_for(lambda: not update_all_dialog(), "Update all confirmation did not close")
    dialog = wait_for(confirmation, "new permissions were not reviewed")
    press_in(dialog, "Cancel")
    wait_for(lambda: not confirmation(), "permission review did not close")
    assert not select.select([process.stdout], [], [], 0.2)[0], "declined update was sent"
    wait_for(lambda: status.name == "No tentacle updates were selected.", "declining every update was not explained")
    focus(update_all)
    key("space")
    press_in(wait_for(update_all_dialog, "Update all did not ask again"), "Update all")
    press_in(wait_for(confirmation, "permission review missing"), "Update")
    value = request()["Tentacle"]
    assert value["Action"] == "upgrade-all", value
    assert value["Upgrades"] == [{"Action": "upgrade", "ID": "echo", "URL": "https://example.org/tentacles", "Entry": None, "ReviewedRevision": "a" * 40}], value
    send(dict(initial, Message="1 tentacle updated."))
    wait_for(lambda: update_all.getState().contains(pyatspi.STATE_SENSITIVE), "Update all response left controls busy")

    # A pushed status change updates the row in place without a refresh button.
    current = update_snapshot()
    current["Entries"][0]["Entry"]["Version"] = "1.1"
    current["Updates"] = []
    send({"TentaclesOnly": True, "Tentacles": current})
    wait_for(lambda: any(node.name == "1.1" for node in walk(table)), "pushed status was not shown")
    wait_for(lambda: not update_all.getState().contains(pyatspi.STATE_SENSITIVE), "Update all stayed enabled")
    wait_for(lambda: update.name == "Update" and not update.getState().contains(pyatspi.STATE_SENSITIVE),
             "the up to date row can still be updated")
    assert table.queryTable().isRowSelected(0), "pushed status lost the selected row"

    # The automatic check box saves at once and keeps focus.
    automatic = named("Check for tentacle updates automatically")
    assert automatic.getState().contains(pyatspi.STATE_CHECKED), "automatic checks shown off"
    focus(automatic)
    key("space")
    assert request()["Tentacle"]["Action"] == "automatic-checks-off"
    current["AutomaticChecks"] = False
    send({"Accepted": True, "Tentacles": current, "Message": "Automatic tentacle update checks are off."})
    wait_for(lambda: status.name == "Automatic tentacle update checks are off.", "check box result missing")
    assert automatic.getState().contains(pyatspi.STATE_FOCUSED), "check box lost focus"
    assert not automatic.getState().contains(pyatspi.STATE_CHECKED), "check box did not follow the snapshot"

    focus(named("Check for updates"))
    key("space")
    assert request()["Tentacle"]["Action"] == "check-updates"
    send({"Accepted": True, "Tentacles": current, "Message": "All tentacles are up to date."})
    wait_for(lambda: status.name == "All tentacles are up to date.", "check result missing")
    focus(named("Cancel"))
    key("space")
    assert process.wait(timeout=5) == 0
    print("PASS: opens on Tentacles, update rows, Update to/Update all Tab order, confirmations, permission review, upgrade and upgrade-all requests, pushed status, automatic check box, Check for updates")
