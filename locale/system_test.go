package locale

import "testing"

func TestSystem(t *testing.T) {
	for v, want := range map[string]Lang{"zh_TW.UTF-8": TraditionalChinese, "zh-Hant-TW": TraditionalChinese,
		"zh_CN.UTF-8": English, "en_US.UTF-8": English, "C": English} {
		t.Setenv("LC_ALL", v)
		if got := System(); got != want {
			t.Errorf("%s = %s, want %s", v, got, want)
		}
	}
}
