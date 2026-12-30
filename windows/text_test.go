package main

import (
	"testing"
	"time"
)

func TestText(t *testing.T) {
	for got, want := range map[string]string{
		wrap("один два три четыре", 8):       "один два\r\nтри\r\nчетыре",
		wrap("раз\r\nдва три", 8):            "раз\r\nдва три",
		wrap("", 8):                          "",
		sentence("не вышло"):                 "Не вышло",
		sentence(""):                         "",
		size(999):                            "999 Б",
		size(1_250_000):                      "1.2 МБ",
		size(3_210_000_000):                  "3.21 ГБ",
		duration(75 * time.Second):           "1:15",
		duration(time.Hour + 62*time.Second): "1:01:02",
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
