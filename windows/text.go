// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func duration(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func size(n int64) string {
	v := float64(n)
	for _, unit := range []string{"Б", "КБ", "МБ"} {
		if v < 1000 {
			if unit == "Б" {
				return fmt.Sprintf("%.0f %s", v, unit)
			}
			return fmt.Sprintf("%.1f %s", v, unit)
		}
		v /= 1000
	}
	return fmt.Sprintf("%.2f ГБ", v)
}

// wrap breaks lines at words: the window's labels do not do it themselves.
func wrap(s string, width int) string {
	var out strings.Builder
	n := 0
	for _, w := range strings.Split(s, " ") {
		l := utf8.RuneCountInString(w)
		if n > 0 && n+1+l > width {
			out.WriteString("\r\n")
			n = 0
		} else if n > 0 {
			out.WriteByte(' ')
			n++
		}
		out.WriteString(w)
		n += l
		if i := strings.LastIndexByte(w, '\n'); i >= 0 {
			n = utf8.RuneCountInString(w[i+1:])
		}
	}
	return out.String()
}

// sentence capitalises an error of the core, which starts small.
func sentence(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
