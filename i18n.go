package main

import (
	"os"
	"strings"
	"sync"
)

// CLI language resolution is intentionally opt-in. Existing installations
// keep the Chinese CLI unless MUSERQUEST_LANG or the global config selects
// English (or "auto", which follows the system locale).
var (
	cliLanguageOnce  sync.Once
	cliLanguageValue string
)

func normalizeCLILanguage(value string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	v = strings.ReplaceAll(v, "_", "-")
	switch {
	case v == "auto":
		return "auto"
	case v == "zh" || strings.HasPrefix(v, "zh-") || v == "chinese":
		return "zh"
	case v == "en" || strings.HasPrefix(v, "en-") || v == "english":
		return "en"
	default:
		return ""
	}
}

func systemLocaleLanguage() string {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		value := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
		if strings.HasPrefix(value, "en") {
			return "en"
		}
		if strings.HasPrefix(value, "zh") {
			return "zh"
		}
	}
	return "zh"
}

func resolveCLILanguage() string {
	if v := normalizeCLILanguage(os.Getenv("MUSERQUEST_LANG")); v != "" {
		if v == "auto" {
			return systemLocaleLanguage()
		}
		return v
	}
	cfg := loadGlobalConfig()
	if v := normalizeCLILanguage(getString(cfg, "language", "")); v != "" {
		if v == "auto" {
			return systemLocaleLanguage()
		}
		return v
	}
	return "zh"
}

func cliLanguage() string {
	cliLanguageOnce.Do(func() {
		cliLanguageValue = resolveCLILanguage()
	})
	return cliLanguageValue
}

func isEnglishCLI() bool {
	return cliLanguage() == "en"
}

// tr translates a Chinese source string to the active CLI language. The
// source string remains the canonical message and the Chinese fallback,
// so the Chinese CLI and every stored/legacy string keep working.
func tr(source string) string {
	if !isEnglishCLI() {
		return source
	}
	if translated, ok := englishMessages[source]; ok {
		return translated
	}
	return source
}
