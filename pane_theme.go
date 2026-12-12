package main

type paneTone uint8

const (
	toneNeutral paneTone = iota
	toneAccent
	toneIncoming
	toneCurrent
	toneWarning
)

type paneColors struct {
	ink, tint, solid, hover string
}

type paneTheme struct {
	text, muted, disabled, surface, selection   string
	neutral, accent, incoming, current, warning paneColors
	incomingWord, currentWord                   string
}

var darkPaneTheme = paneTheme{
	text: "#edf2fa", muted: "#a6adb6", disabled: "#919aaa", surface: "#1c2635", selection: "#273344",
	neutral:      paneColors{"#edf2fa", "#243244", "#34465c", "#3e526e"},
	accent:       paneColors{"#9dc5ff", "#253a57", "#245ab1", "#356dcb"},
	incoming:     paneColors{"#6bc28a", "#23392c", "#28734e", "#317f59"},
	current:      paneColors{"#eb7079", "#3b252a", "#923c52", "#a94e66"},
	warning:      paneColors{"#e2b96e", "#463b29", "#795425", "#906631"},
	incomingWord: "#315c41", currentWord: "#63353d",
}

var lightPaneTheme = paneTheme{
	text: "#233248", muted: "#515d6c", disabled: "#737e8d", surface: "#eef3f9", selection: "#dfe7f1",
	neutral:      paneColors{"#233248", "#e1e9f3", "#41566e", "#c5d5e9"},
	accent:       paneColors{"#245ab1", "#dbe9fb", "#245ab1", "#356dcb"},
	incoming:     paneColors{"#28603d", "#d9e7d9", "#28734e", "#347e58"},
	current:      paneColors{"#973844", "#f0dadc", "#923c52", "#a64158"},
	warning:      paneColors{"#805115", "#f3e7cb", "#795425", "#906631"},
	incomingWord: "#bbd5bf", currentWord: "#e5bfc4",
}

func (m *paneModel) theme() paneTheme {
	if m.light {
		return lightPaneTheme
	}
	return darkPaneTheme
}

func (p paneTheme) colors(tone paneTone) paneColors {
	switch tone {
	case toneAccent:
		return p.accent
	case toneIncoming:
		return p.incoming
	case toneCurrent:
		return p.current
	case toneWarning:
		return p.warning
	default:
		return p.neutral
	}
}
