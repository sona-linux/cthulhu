# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""Tentacle management action routing with fixture responses, no downloads."""
import hashlib
import io
import os
import select
import shutil
import subprocess
import tarfile
import tempfile

from native_x11 import wait_for


def check_page(pyatspi, process, window, nodes, named, walk, focus, key,
               request, send, initial, application):
    tab = next(node for node in nodes
               if node.name == "Tentacles" and node.getRole() == pyatspi.ROLE_PAGE_TAB)
    assert tab.parent.querySelection().selectChild(tab.getIndexInParent())
    origin = "https://example.org/tentacles"
    repository = {"URL": origin, "ID": "example.source", "Name": "Example",
                  "Tentacles": [{"ID": "echo", "Name": "Example package", "Version": "1.0",
                                 "Capabilities": ["presentation", "output-observe", "keyboard-inject"], "Releases": [{}]}]}
    snapshot = {"Entries": [], "Repositories": [repository]}
    table = next(node for node in walk(window)
                 if node.name == "Tentacles" and node.getRole() == pyatspi.ROLE_TABLE)

    def press(name):
        button = named(name)
        wait_for(lambda: button.getState().contains(pyatspi.STATE_SENSITIVE), name + " disabled")
        focus(button)
        key("space")

    status_node = named(initial["Message"])

    def accept(action, package_id="", url=""):
        value = request()["Tentacle"]
        assert value == {"Action": action, "ID": package_id, "URL": url, "Entry": None}, value
        message = "Accepted " + action
        if action == "settings":
            # Successful settings replies intentionally leave the status alone.
            # Observe a changed snapshot cell as the response barrier instead.
            snapshot["Entries"][0]["Message"] = message
        send(dict(initial, Tentacles=snapshot, Message=message))
        if action == "settings":
            wait_for(lambda: any(node.name == message for node in walk(table)),
                     "settings response was not rendered")
        else:
            wait_for(lambda: status_node.name == message, action + " response missing")
        wait_for(lambda: named("Refresh status").getState().contains(pyatspi.STATE_SENSITIVE),
                 action + " left preferences busy")

    url_entry = next(node for node in walk(window)
                     if node.name == "Repository URL" and
                     node.getState().contains(pyatspi.STATE_EDITABLE))
    url_entry.queryEditableText().setTextContents(origin)
    press("Add repository")
    accept("repository-add", url=origin)
    wait_for(lambda: table.queryTable().nRows == 1, "catalog row missing")
    focus(table)
    key("Home")

    def confirmation():
        for app in pyatspi.Registry.getDesktop(0):
            for node in app:
                if node and node.getRole() in (pyatspi.ROLE_DIALOG, pyatspi.ROLE_ALERT):
                    if any("Only install packages" in child.name for child in walk(node)):
                        return node
        return None

    def answer(label):
        dialog = wait_for(confirmation, "install confirmation missing")
        message = " ".join(node.name for node in walk(dialog))
        assert "Example package version 1.0" in message, message
        assert "send speech and braille messages" in message, message
        assert "share local reader output with the remote controller" in message, message
        assert "type and press keys on this computer" in message, message
        assert "Each session requires local approval" in message, message
        button = next(node for node in walk(dialog)
                      if node.name == label and node.getRole() == pyatspi.ROLE_PUSH_BUTTON)
        focus(button)
        key("space")
        wait_for(lambda: not confirmation(), "confirmation did not close")

    press("Install")
    answer("Cancel")
    assert not select.select([process.stdout], [], [], 0.2)[0], "Cancel submitted installation"
    press("Install")
    answer("Install")
    entry = {"ID": "installed-echo", "LocalID": "echo", "Name": "Example package",
             "Version": "1.0", "Repository": origin, "RepositoryID": "example.source",
             "Presentation": True, "Enabled": False}
    status = {"Entry": entry, "State": "disabled"}
    snapshot["Entries"] = [status]
    accept("install", "echo", origin)
    focus(table)
    key("Home", "space")
    entry["Enabled"], status["State"] = True, "active"
    accept("enable", entry["ID"])
    # A legacy active tentacle has no declaration; a second declares the
    # conflict. Cancel must submit no request, and confirmation must carry
    # the exact installed ID.
    other = {"ID": "installed-other", "Name": "Other assistant", "LocalID": "other",
             "Conflicts": ["echo"], "Enabled": False}
    other_status = {"Entry": other, "State": "disabled"}
    snapshot["Entries"].append(other_status)
    press("Refresh status")
    accept("list")
    wait_for(lambda: table.queryTable().nRows == 2, "conflicting entry missing")

    def conflict_dialog():
        for app in pyatspi.Registry.getDesktop(0):
            for node in app:
                if node and node.getRole() in (pyatspi.ROLE_DIALOG, pyatspi.ROLE_ALERT):
                    if any("conflicts with" in (child.name or "") for child in walk(node)):
                        return node
        return None

    def answer_conflict(label):
        dialog = wait_for(conflict_dialog, "conflict confirmation missing")
        message = " ".join(node.name for node in walk(dialog))
        assert "Other assistant" in message and "Example package" in message, message
        button = next(node for node in walk(dialog)
                      if node.name == label and node.getRole() == pyatspi.ROLE_PUSH_BUTTON)
        focus(button)
        key("space")
        wait_for(lambda: not conflict_dialog(), "conflict confirmation did not close")

    def select_other():
        focus(table)
        key("Home")
        key("Down")
        wait_for(lambda: table.queryTable().isRowSelected(1), "conflicting row was not selected")
        key("space")

    select_other()
    answer_conflict("Cancel")
    assert not select.select([process.stdout], [], [], 0.2)[0], "Cancel enabled a conflicting tentacle"
    select_other()
    answer_conflict("Disable and continue")
    value = request()["Tentacle"]
    assert value == {"Action": "enable", "ID": other["ID"], "URL": "", "Entry": None,
                     "DisableConflicts": [entry["ID"]]}, value
    # Restore the original fixture for the other independent UI checks.
    snapshot["Entries"] = [status]
    send(dict(initial, Tentacles=snapshot, Message="Accepted conflict switch"))
    wait_for(lambda: status_node.name == "Accepted conflict switch", "switch response missing")
    focus(table)
    key("Home")
    press("Retry")
    accept("retry", entry["ID"])
    press("Settings")
    accept("settings", entry["ID"])
    focus(table)
    key("space")
    entry["Enabled"], status["State"] = False, "disabled"
    accept("disable", entry["ID"])
    press("Remove tentacle")
    snapshot["Entries"] = []
    accept("remove", entry["ID"])
    press("Refresh status")
    accept("list")
    repositories = named("Tentacle repositories")
    assert repositories.querySelection().selectChild(1), "repository tab missing"
    press("Refresh repository")
    accept("repository-refresh", url=origin)
    press("Remove repository")
    snapshot["Repositories"] = []
    accept("repository-remove", url=origin)
    wait_for(lambda: table.queryTable().nRows == 0, "removed repository left rows")
    check_install_file(pyatspi, process, window, named, walk, focus, key, press,
                       request, send, initial, snapshot, table, status_node)
    press("Cancel")
    assert process.wait(timeout=5) == 0
    print("PASS: repository actions, install confirmation/Cancel, enable/disable, retry, settings, remove, refresh, install from file")


def package_file(directory):
    """A valid release archive whose entry point is this machine's true(1)."""
    manifest = ("format-version = 1\nid = \"filed\"\nname = \"Example file package\"\n"
                "version = \"2.0\"\nruntime = \"native\"\nplatforms = [\"linux\"]\n"
                "entry-point = [\"bin/filed\"]\napis = [\"commands\", \"presentation\"]\n"
                "capabilities = [\"presentation\"]\n\n[protocol]\nmajor = 1\nminor = 0\n").encode()
    filename = os.path.join(directory, "filed-2.0-linux.tar.gz")
    with tarfile.open(filename, "w:gz") as archive:
        member = tarfile.TarInfo("tentacle.toml")
        member.size, member.mode = len(manifest), 0o644
        archive.addfile(member, io.BytesIO(manifest))
        program = shutil.which("true")
        member = archive.gettarinfo(os.path.realpath(program), "bin/filed")
        member.mode, member.uname, member.gname = 0o755, "", ""
        with open(program, "rb") as data:
            archive.addfile(member, data)
    with open(filename, "rb") as data:
        return filename, hashlib.sha256(data.read()).hexdigest()


def check_install_file(pyatspi, process, window, named, walk, focus, key, press,
                       request, send, initial, snapshot, table, status_node):
    directory = tempfile.mkdtemp(prefix="cthulhu-package-test-")
    try:
        filename, digest = package_file(directory)

        def dialog(text):
            for app in pyatspi.Registry.getDesktop(0):
                for node in app:
                    if node and node.getRole() in (pyatspi.ROLE_DIALOG, pyatspi.ROLE_ALERT, pyatspi.ROLE_FILE_CHOOSER):
                        if node.name == text or any(text in (child.name or "") for child in walk(node)):
                            return node
            return None

        def choose():
            press("Install from file")
            wait_for(lambda: dialog("Install tentacle from file"), "file chooser missing")
            # A new toplevel gets no X focus without a window manager; type the
            # path as a user would, in the location entry Ctrl+L opens.
            chooser_id = subprocess.check_output(["xdotool", "search", "--onlyvisible", "--name",
                                                  "^Install tentacle from file$"], text=True).splitlines()[0]
            subprocess.run(["xdotool", "windowfocus", "--sync", chooser_id], check=True)
            key("ctrl+l")
            subprocess.run(["xdotool", "type", "--clearmodifiers", filename], check=True)
            # GTK enables Open once it has taken the typed path; activating it
            # earlier leaves the chooser open.
            def open_button():
                return next((node for node in walk(dialog("Install tentacle from file"))
                             if node.name == "Open" and node.getRole() == pyatspi.ROLE_PUSH_BUTTON
                             and node.getState().contains(pyatspi.STATE_SENSITIVE)), None)
            wait_for(open_button, "file chooser did not accept the typed path")
            open_button().queryAction().doAction(0)
            wait_for(lambda: not dialog("Install tentacle from file"), "file chooser did not close")

        def answer(label):
            review = wait_for(lambda: dialog("Package SHA-256"), "file confirmation missing")
            message = " ".join(node.name for node in walk(review))
            for text in ("Install and enable Example file package version 2.0 from the file filed-2.0-linux.tar.gz?",
                         "send speech and braille messages", "comes from a file, not a repository",
                         "Only install packages from publishers you trust", "Package SHA-256: " + digest):
                assert text in message, message
            button = next(node for node in walk(review)
                          if node.name == label and node.getRole() == pyatspi.ROLE_PUSH_BUTTON)
            focus(button)
            key("space")
            wait_for(lambda: not dialog("Package SHA-256"), "file confirmation did not close")

        # The new button sits between Add repository and the repository tabs.
        add_button, file_button = named("Add repository"), named("Install from file")
        focus(add_button)
        key("Tab")
        wait_for(lambda: file_button.getState().contains(pyatspi.STATE_FOCUSED), "Tab did not reach Install from file")
        key("shift+Tab")
        wait_for(lambda: add_button.getState().contains(pyatspi.STATE_FOCUSED), "Shift+Tab did not leave Install from file")
        choose()
        answer("Cancel")
        assert not select.select([process.stdout], [], [], 0.2)[0], "Cancel submitted a file installation"
        choose()
        answer("Install and enable")
        value = request()["Tentacle"]
        expected = {"Action": "file-install-enable", "ID": "filed", "URL": "", "Entry": None,
                    "Path": filename, "SHA256": digest}
        assert value == expected, value
        entry = {"ID": "pkg-file", "LocalID": "filed", "Name": "Example file package", "Version": "2.0",
                 "PackageDirectory": "/packages/package-1", "Presentation": True, "Enabled": True}
        snapshot["Entries"] = [{"Entry": entry, "State": "active"}]
        message = "Accepted file-install-enable"
        send(dict(initial, Tentacles=snapshot, Message=message))
        wait_for(lambda: status_node.name == message, "file install response missing")
        wait_for(lambda: any(node.name == "Installed from file" for node in walk(table)),
                 "file package source not shown")
        focus(table)
        key("Home")
        press("Update")
        wait_for(lambda: "use Install from file with the newer package" in status_node.name,
                 "update of a file package was not explained")
        assert not select.select([process.stdout], [], [], 0.2)[0], "Update sent a request for a file package"
    finally:
        shutil.rmtree(directory)
