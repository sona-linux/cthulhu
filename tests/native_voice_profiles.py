"""Private GTK/AT-SPI acceptance for the primary voice profile editor."""
import subprocess

from native_x11 import wait_for


def check_profiles(window, initial, send, request, windowNodes):
    import pyatspi

    def walk(node):
        yield node
        for child in node:
            if child is not None:
                yield from walk(child)

    windowControls = {(node.name.rstrip(":"), node.getRole()): node for node in windowNodes if node.name}

    def named(root, name, role=None):
        if root is window:
            return windowControls[(name, role)]
        return next(node for node in walk(root) if node.name == name
                    and (role is None or node.getRole() == role or role == pyatspi.ROLE_ENTRY and node.getRole() == pyatspi.ROLE_TEXT))

    def activate(root, name):
        control = named(root, name, pyatspi.ROLE_PUSH_BUTTON)
        assert control.queryAction().doAction(0), name

    def dialog():
        for application in pyatspi.Registry.getDesktop(0):
            for candidate in application:
                if candidate and candidate.name == "Voice Profile":
                    return candidate

    def open_editor(button):
        activate(window, button)
        editor = wait_for(dialog, "profile dialog missing")
        xid = subprocess.check_output(["xdotool", "search", "--onlyvisible", "--name", "^Voice Profile$"], text=True).splitlines()[0]
        subprocess.run(["xdotool", "windowfocus", xid], check=True)
        name = named(editor, "Voice Profile Name", pyatspi.ROLE_ENTRY)
        wait_for(lambda: name.getState().contains(pyatspi.STATE_FOCUSED), "profile name not initially focused")
        subprocess.run(["xdotool", "key", "--clearmodifiers", "Tab"], check=True)
        synth = named(editor, "Synthesizer", pyatspi.ROLE_COMBO_BOX)
        # GTK focuses an internal toggle button that is absent from the AT-SPI
        # child tree. Operate the focused combo to verify real Tab navigation.
        subprocess.run(["xdotool", "key", "--clearmodifiers", "space"], check=True)
        wait_for(lambda: any(n.getRole() == pyatspi.ROLE_MENU and n.getState().contains(pyatspi.STATE_SHOWING)
                             for n in walk(synth)), "Tab did not reach an operable synthesizer combo")
        subprocess.run(["xdotool", "key", "--clearmodifiers", "Escape"], check=True)
        subprocess.run(["xdotool", "key", "--clearmodifiers", "shift+Tab"], check=True)
        wait_for(lambda: name.getState().contains(pyatspi.STATE_FOCUSED), "Shift+Tab did not return to name")
        return editor

    def choose(editor, label, index):
        assert named(editor, label, pyatspi.ROLE_COMBO_BOX).querySelection().selectChild(index), label

    def preview_until(matches, description, acknowledge=True):
        for _ in range(30):
            preview = request()
            assert preview.get("Preview"), (description, preview)
            values = preview["Values"]
            assert values["EchoVoice"] == initial["Values"]["EchoVoice"], values
            assert values["SystemVoice"] == initial["Values"]["SystemVoice"], values
            if matches(values):
                if acknowledge:
                    send({"Preview": True, "Accepted": True})
                return values
            send({"Preview": True, "Accepted": True})
        raise AssertionError(description)

    def parent_voice(values):
        return (values["Rate"] == initial["Values"]["Rate"]
                and values["SpeechOutputModule"] == initial["Values"].get("SpeechOutputModule", ""))

    tabs = next(node for node in windowNodes if node.getRole() == pyatspi.ROLE_PAGE_TAB_LIST)
    index = next(i for i, child in enumerate(tabs) if child.name == "Voice Profiles")
    assert tabs.querySelection().selectChild(index)
    editor = open_editor("Add Voice Profile")
    preview_until(parent_voice, "new editor did not preview its initial voice")
    named(editor, "Rate", pyatspi.ROLE_SPIN_BUTTON).queryValue().currentValue = 25
    preview_until(lambda values: values["Rate"] == 25, "profile rate was not previewed", acknowledge=False)
    # Keep that preview in flight, then supersede it and cancel the child.
    rate = named(editor, "Rate", pyatspi.ROLE_SPIN_BUTTON)
    rate.queryValue().currentValue = 35
    wait_for(lambda: rate.queryValue().currentValue == 35, "newer profile rate missing")
    named(editor, "Voice Profile Name", pyatspi.ROLE_ENTRY).queryEditableText().setTextContents("Discarded")
    activate(editor, "Cancel")
    wait_for(lambda: dialog() is None, "Cancel did not close child")
    send({"Preview": True, "Accepted": True})
    preview_until(parent_voice, "Cancel did not restore the parent voice")
    assert not any(n.name == "Discarded" for n in walk(window)), "cancelled profile retained"

    editor = open_editor("Add Voice Profile")
    choose(editor, "Synthesizer", 1)
    device = named(editor, "Serial device", pyatspi.ROLE_ENTRY)
    wait_for(lambda: device.getState().contains(pyatspi.STATE_SHOWING), "serial settings did not appear")
    device.queryEditableText().setTextContents("/dev/fixture-synth")
    activate(editor, "Save Voice Profile")
    wait_for(lambda: dialog() is None, "hardware profile did not save")
    preview_until(parent_voice, "Save did not restore the parent voice")

    editor = open_editor("Add Voice Profile")
    choose(editor, "Module", 1)
    language = named(editor, "Language", pyatspi.ROLE_COMBO_BOX)
    wait_for(lambda: language.childCount and language.querySelection().nSelectedChildren >= 0, "language missing")
    # Catalog order is English, then Spanish; default is the first choice.
    choose(editor, "Language", 2)
    voice = named(editor, "Voice", pyatspi.ROLE_COMBO_BOX)
    wait_for(lambda: any(n.name.startswith("Spanish test voice") for n in walk(voice)), "Spanish voice missing")
    choose(editor, "Voice", 1)
    named(editor, "Rate", pyatspi.ROLE_SPIN_BUTTON).queryValue().currentValue = 20
    preview_until(lambda values: values["Rate"] == 20 and values["SpeechOutputModule"] == "test-module"
                  and values.get("SpeechVoiceFamily", {}).get("Name") == "Spanish test voice",
                  "module, language, voice and rate were not previewed in the child editor")
    activate(editor, "Save Voice Profile")
    wait_for(lambda: dialog() is None, "software profile did not save")
    preview_until(parent_voice, "saving a software profile did not restore the parent voice")

    profilesControl = named(window, "Voice Profiles", pyatspi.ROLE_COMBO_BOX)
    assert profilesControl.querySelection().selectChild(1)
    editor = open_editor("Edit Voice Profile")
    preview_until(lambda values: values["Rate"] == 20, "Edit did not preview the saved profile")
    assert named(editor, "Voice Profile Name", pyatspi.ROLE_ENTRY).queryText().getText(0, -1) == "test-module Spanish test voice"
    named(editor, "Voice Profile Name", pyatspi.ROLE_ENTRY).queryEditableText().setTextContents("DECtalk")
    activate(editor, "Save Voice Profile")
    wait_for(lambda: any("already exists" in n.name for n in walk(editor)), "duplicate name not rejected")
    activate(editor, "Cancel")
    wait_for(lambda: dialog() is None, "duplicate cancellation failed")
    preview_until(parent_voice, "Edit cancellation did not restore the parent voice")
    activate(window, "Use Voice Profile")
    wait_for(lambda: named(window,"Rate",pyatspi.ROLE_SLIDER).queryValue().currentValue==20, "Use did not load primary controls")
    preview_until(lambda values: values["Rate"] == 20, "Use did not preview the selected profile")
    activate(window, "Apply")
    while True:
        applied = request()
        if not applied.get("Preview"):
            break
        send({"Preview": True, "Accepted": True})
    values = applied["Values"]
    profiles = values["VoiceProfiles"]["Profiles"]
    assert [p["Name"] for p in profiles] == ["DECtalk", "test-module Spanish test voice"], profiles
    assert values["Rate"] == 20 and values["SpeechVoiceFamily"]["Name"] == "Spanish test voice", values
    assert values["EchoVoice"] == initial["Values"].get("EchoVoice", {"Rate": None, "AveragePitch": None, "Gain": None, "Family": None}), values["EchoVoice"]
    assert values["SystemVoice"] == initial["Values"]["SystemVoice"], values["SystemVoice"]
    statusNode=next(node for (name,_),node in windowControls.items() if name==initial["Message"])
    send(dict(initial, Values=values, Message="Profiles saved."))
    wait_for(lambda: statusNode.name=="Profiles saved." and named(window, "Apply", pyatspi.ROLE_PUSH_BUTTON).getState().contains(pyatspi.STATE_SENSITIVE), "Apply did not complete")
    activate(window, "Remove Voice Profile")
    wait_for(lambda: len([node for node in walk(profilesControl) if node.getRole()==pyatspi.ROLE_MENU_ITEM])==1,"Remove did not update profile choices")
    activate(window, "Apply")
    applied = request()
    while applied.get("Preview"):
        send({"Preview": True, "Accepted": True})
        applied = request()
    assert len(applied["Values"]["VoiceProfiles"]["Profiles"]) == 1, applied
    print("PASS: GTK profile previews, parent restoration, Tab traversal, naming, duplicates, cancel, use, remove, and auxiliary voices")
