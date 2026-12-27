package app

import (
	"path/filepath"
	"regexp"
	"strings"
)

var ep = regexp.MustCompile("(?i)\\bS[0-9]{1,2}E[0-9]{1,3}\\b")

func identify(k string) film {
	base := strings.TrimSuffix(filepath.Base(k), filepath.Ext(k))
	name := strings.NewReplacer(".", " ", "_", " ").Replace(base)
	f := film{Name: name}
	if x := ep.FindString(name); x != "" {
		f.Ep = strings.ToUpper(x)
		f.Name = strings.Trim(strings.Split(name, x)[0], " -")
		if f.Name == "" {
			f.Name = filepath.Base(filepath.Dir(k))
		}
	}
	return f
}
func cmpStamp(x, y film) int {
	if x.Stamp > y.Stamp {
		return -1
	}
	if x.Stamp < y.Stamp {
		return 1
	}
	return 0
}
