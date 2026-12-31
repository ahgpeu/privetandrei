// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"golang.org/x/sys/windows"
	"rsc.io/qr"
)

const title = "privet@ndrei дома"

func main() {
	if err := window(); err != nil {
		walk.MsgBox(nil, title, err.Error(), walk.MsgBoxIconError)
		os.Exit(1)
	}
}

// logFile starts anew at 5 MB and keeps the one before.
type logFile struct {
	mu   sync.Mutex
	path string
	f    *os.File
	n    int64
}

func (l *logFile) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil && l.n > 5_000_000 {
		_ = l.f.Close()
		_ = os.Rename(l.path, l.path+".old")
		l.f = nil
	}
	if l.f == nil {
		f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return 0, err
		}
		l.f = f
		if fi, err := f.Stat(); err == nil {
			l.n = fi.Size()
		}
	}
	n, err := l.f.Write(b)
	l.n += int64(n)
	return n, err
}

// stayAwake keeps Windows from sleeping of itself while the program runs; the screen may go
// dark. A closed lid and the power button it does not stop. The state belongs to a thread.
func stayAwake() {
	go func() {
		runtime.LockOSThread()
		set := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")
		for {
			if r, _, _ := set.Call(0x80000000 | 0x00000001); r == 0 { // ES_CONTINUOUS | ES_SYSTEM_REQUIRED
				log.Printf("home: Windows did not promise to stay awake")
			}
			time.Sleep(time.Minute)
		}
	}()
}

type ui struct {
	h *host

	w                       *walk.MainWindow
	head, det               *walk.Label
	list                    *walk.ListBox
	code                    *walk.ImageView
	add, remove, copy, logb *walk.PushButton
	lan                     *walk.CheckBox

	rows  []string
	seen  []visit
	shown string // the link in the picture
	pic   *walk.Bitmap
	log   string
}

func window() error {
	name, _ := windows.UTF16PtrFromString(`Local\privetandrei-home`)
	if _, err := windows.CreateMutex(nil, false, name); err == windows.ERROR_ALREADY_EXISTS {
		return fmt.Errorf("Программа уже запущена. Найдите её окно на панели задач.")
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(config, "privetandrei-home")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	u := &ui{log: filepath.Join(dir, "log.txt")}
	log.SetOutput(&logFile{path: u.log})
	if f, err := os.OpenFile(filepath.Join(dir, "crash.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
		_ = f.Close()
	}
	v := windows.RtlGetVersion()
	log.Printf("home: %s on Windows %d.%d.%d", version, v.MajorVersion, v.MinorVersion, v.BuildNumber)
	if u.h, err = openHost(dir); err != nil {
		return err
	}
	stayAwake()
	return u.run()
}

func (u *ui) run() error {
	var icon Property
	if i, err := walk.NewIconFromResourceId(1); err == nil {
		icon = i
	}
	big := Font{Family: "Segoe UI Semibold", PointSize: 15}
	err := MainWindow{
		AssignTo: &u.w, Title: title + " " + version, Icon: icon,
		Size: Size{Width: 860, Height: 640}, MinSize: Size{Width: 820, Height: 600},
		Font:   Font{Family: "Segoe UI", PointSize: 10},
		Layout: HBox{Margins: Margins{Left: 16, Top: 14, Right: 16, Bottom: 14}, Spacing: 16},
		Children: []Widget{
			Composite{Layout: VBox{MarginsZero: true, Spacing: 8}, MaxSize: Size{Width: 340}, Children: []Widget{
				Label{AssignTo: &u.head, Text: "Запускается", Font: big},
				Label{AssignTo: &u.det, Text: " \r\n \r\n "},
				Label{Text: "Устройства", Font: Font{Family: "Segoe UI", PointSize: 10, Bold: true}},
				ListBox{AssignTo: &u.list, Model: []string{}, OnCurrentIndexChanged: u.draw, StretchFactor: 1},
				PushButton{AssignTo: &u.add, Text: "Добавить устройство", Enabled: false, OnClicked: u.addOne},
				PushButton{AssignTo: &u.remove, Text: "Удалить выбранное", Enabled: false, OnClicked: u.removeOne},
				CheckBox{AssignTo: &u.lan, Text: "Пускать в домашнюю сеть", OnCheckedChanged: u.setLAN},
				Label{Text: "Принтер, файлы, камеры и настройки роутера\r\nстанут доступны всем устройствам из списка."},
				PushButton{AssignTo: &u.logb, Text: "Скопировать лог", OnClicked: u.copyLog},
			}},
			Composite{Layout: VBox{MarginsZero: true, Spacing: 8}, StretchFactor: 1, Children: []Widget{
				ImageView{AssignTo: &u.code, Mode: ImageViewModeShrink, MinSize: Size{Width: 440, Height: 440}, StretchFactor: 1},
				PushButton{AssignTo: &u.copy, Text: "Скопировать ссылку", Enabled: false, OnClicked: u.copyLink},
			}},
		},
	}.Create()
	if err != nil {
		return err
	}
	u.lan.SetChecked(u.h.s.LAN)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		err := u.h.run(ctx)
		done <- err
		if err != nil {
			log.Printf("home: %v", err)
			u.w.Synchronize(func() { u.fail(err); _ = u.w.Close() })
		}
	}()
	u.w.Closing().Attach(func(canceled *bool, _ walk.CloseReason) {
		if u.anybody() && walk.MsgBox(u.w, title, "Закрыть программу? Подключённые устройства останутся без интернета.", walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != walk.DlgCmdYes {
			*canceled = true
		}
	})
	u.w.Synchronize(u.refresh)
	go func() {
		for range time.Tick(time.Second) {
			u.w.Synchronize(u.refresh)
		}
	}()
	u.w.Run()
	stop()
	select { // out of the call before the end
	case <-done:
	case <-time.After(4 * time.Second):
	}
	return nil
}

func (u *ui) anybody() bool {
	for _, v := range u.seen {
		if v.online() {
			return true
		}
	}
	return false
}

func (u *ui) fail(err error) { walk.MsgBox(u.w, title, err.Error(), walk.MsgBoxIconError) }

func set(l *walk.Label, s string) {
	if l.Text() != s {
		_ = l.SetText(s)
	}
}

func (u *ui) refresh() {
	st := u.h.status()
	u.seen = st.Seen
	online := 0
	var rows []string
	for _, v := range st.Seen {
		row := v.Name + "   не подключено"
		if v.online() {
			online++
			row = fmt.Sprintf("%s   подключено, ↓ %s ↑ %s", v.Name, size(v.Down), size(v.Up))
		}
		rows = append(rows, row)
	}
	switch {
	case !st.Ready && st.Fail != "":
		set(u.head, "Нет связи с VK")
		set(u.det, "Проверьте интернет. Программа пробует\r\nподключиться сама.\r\n ")
	case !st.Ready:
		set(u.head, "Подключается к VK")
		set(u.det, "Обычно это несколько секунд.\r\n \r\n ")
	case len(rows) == 0:
		set(u.head, "Готово")
		set(u.det, "Нажмите «Добавить устройство» и\r\nотсканируйте код в приложении на телефоне.\r\n ")
	default:
		set(u.head, fmt.Sprintf("Готово, подключено: %d", online))
		set(u.det, "Не закрывайте это окно. Компьютер сам\r\nне уснёт, экран может погаснуть.\r\nКрышку ноутбука не закрывайте.")
	}
	u.add.SetEnabled(st.Ready)
	if strings.Join(rows, "\n") != strings.Join(u.rows, "\n") {
		i := u.list.CurrentIndex()
		u.rows = rows
		_ = u.list.SetModel(rows)
		if i < 0 {
			i = 0
		}
		if i < len(rows) {
			_ = u.list.SetCurrentIndex(i)
		}
	}
	u.draw()
}

// draw shows the chosen device's code; it is made anew when the PC's address has changed.
func (u *ui) draw() {
	i, link := u.list.CurrentIndex(), ""
	if i >= 0 && i < len(u.seen) {
		link, _ = u.h.link(u.seen[i].person)
	}
	u.remove.SetEnabled(i >= 0 && i < len(u.seen))
	u.copy.SetEnabled(link != "")
	if link == u.shown {
		return
	}
	u.shown = link
	var pic *walk.Bitmap
	if link != "" {
		c, err := qr.Encode(link, qr.L)
		if err != nil {
			log.Printf("home: %v", err)
			return
		}
		if pic, err = walk.NewBitmapFromImageForDPI(picture(c, 5), 96); err != nil {
			log.Printf("home: %v", err)
			return
		}
		_ = u.code.SetImage(pic)
	} else {
		_ = u.code.SetImage(nil)
	}
	if u.pic != nil {
		u.pic.Dispose()
	}
	u.pic = pic
}

// picture draws the code with its white border: the library's own image does not scale.
func picture(c *qr.Code, scale int) image.Image {
	n := (c.Size + 8) * scale
	img := image.NewGray(image.Rect(0, 0, n, n))
	for i := range img.Pix {
		if !c.Black(i%n/scale-4, i/n/scale-4) {
			img.Pix[i] = 255
		}
	}
	return img
}

func (u *ui) addOne() {
	if _, err := u.h.add(""); err != nil {
		u.fail(err)
		return
	}
	u.refresh()
	_ = u.list.SetCurrentIndex(len(u.seen) - 1)
	u.draw()
}

func (u *ui) removeOne() {
	i := u.list.CurrentIndex()
	if i < 0 || i >= len(u.seen) {
		return
	}
	p := u.seen[i]
	if walk.MsgBox(u.w, title, "Удалить «"+p.Name+"»? Подключиться по его коду будет нельзя.", walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != walk.DlgCmdYes {
		return
	}
	if err := u.h.remove(p.IP); err != nil {
		u.fail(err)
	}
	u.refresh()
}

func (u *ui) setLAN() {
	if on := u.lan.Checked(); on != u.h.status().LAN {
		if err := u.h.setLAN(on); err != nil {
			u.fail(err)
		}
	}
}

func (u *ui) copyLink() {
	if err := walk.Clipboard().SetText(u.shown); err != nil {
		u.fail(err)
	}
}

func (u *ui) copyLog() {
	raw, err := os.ReadFile(u.log)
	if err != nil {
		u.fail(err)
		return
	}
	if len(raw) > 200_000 {
		raw = raw[len(raw)-200_000:]
	}
	if err := walk.Clipboard().SetText(strings.ToValidUTF8(string(raw), "")); err != nil {
		u.fail(err)
	}
}

func size(n int64) string {
	switch v := float64(n); {
	case v < 1e6:
		return fmt.Sprintf("%.0f КБ", v/1e3)
	case v < 1e9:
		return fmt.Sprintf("%.0f МБ", v/1e6)
	default:
		return fmt.Sprintf("%.1f ГБ", v/1e9)
	}
}
