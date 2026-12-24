package locale

import (
	"os"
	"strings"
)

// System is the language of the user's system, or English.
func System() Lang {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(key); v != "" {
			return pick(v)
		}
	}
	return pick(systemName())
}

func pick(name string) Lang {
	name = strings.ToLower(strings.ReplaceAll(name, "_", "-"))
	for _, p := range []string{"zh-tw", "zh-hk", "zh-mo", "zh-hant"} {
		if strings.HasPrefix(name, p) {
			return TraditionalChinese
		}
	}
	return English
}
