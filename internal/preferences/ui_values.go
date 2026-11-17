// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package preferences

func (session *uiSession) setValues(values Values) {
	session.profiles = values.VoiceProfiles.Clone()
	session.populateProfiles(0)
	// The Wine page exists only in global preferences. Application
	// preferences retain the values their base carries and submit them
	// unchanged, so they are never a Wine editing surface.
	session.wine = cloneWineSettings(values.Wine)
	if session.wineEditable {
		setWineValues(values.Wine)
	}
	setPronunciations(values.Pronunciations)
	setTextAttributes(values.TextAttributes)
	setOCRValues(values.OCR)
	session.setGeneralValues(values)
	setSoundChecks(values)
	setSpeechSupport(values)
	session.setBrailleValues(values)
	session.setSoundValues(values)
	session.setEchoVoice(values)
	session.setSpeechVoice(values)
	setEchoChecks(values)
	setSpeechPresentation(values)
}

func (session *uiSession) getValues() (Values, error) {
	var values Values
	values.VoiceProfiles = session.profiles.Clone()
	var err error
	if session.wineEditable {
		if values.Wine, err = getWineValues(); err != nil {
			return values, err
		}
	} else {
		values.Wine = cloneWineSettings(session.wine)
	}
	if values.Pronunciations, err = getPronunciations(); err != nil {
		return values, err
	}
	values.TextAttributes = getTextAttributes()
	values.OCR = getOCRValues()
	if err := session.getGeneralValues(&values); err != nil {
		return values, err
	}
	getSoundChecks(&values)
	getSpeechSupport(&values)
	if err := session.getBrailleValues(&values); err != nil {
		return values, err
	}
	if err := session.getSoundValues(&values); err != nil {
		return values, err
	}
	getEchoChecks(&values)
	getReading(&values)
	if err := session.getSpeechValues(&values); err != nil {
		return values, err
	}
	return values, nil
}
