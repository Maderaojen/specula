package deps

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// moreDirs are searched when a program is not on PATH: the PATH of a new
// terminal, because what was just installed is not on that of this one.
func moreDirs() []string {
	dirs := []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WinGet", "Links")}
	for _, at := range []struct {
		root registry.Key
		path string
	}{
		{registry.CURRENT_USER, "Environment"},
		{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`},
	} {
		k, err := registry.OpenKey(at.root, at.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if v, _, err := k.GetStringValue("Path"); err == nil {
			if full, err := registry.ExpandString(v); err == nil {
				v = full
			}
			dirs = append(dirs, filepath.SplitList(v)...)
		}
		k.Close()
	}
	return dirs
}
