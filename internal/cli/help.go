package cli

import (
	"os"

	"github.com/egoist/mygo/i18n"

	"snipgo/locales"
)

func localizeHelp(help fields) {
	var tag string
	for _, variable := range []string{"MYGO_LOCALE", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := os.Getenv(variable); value != "" {
			tag = i18n.Normalize(value)
			break
		}
	}
	m := locales.In(tag)
	switch help["command"] {
	case "clipboard", "timeline":
		help["access"] = m.ClipAgentDetail()
	case "template":
		help["theme"] = m.CliTemplateHelp()
	case "record":
		help["audio"] = m.CliRecordHelp()
	default:
		help["record_audio"] = m.CliRecordHelp()
		help["template_theme"] = m.CliTemplateHelp()
	}
}
