// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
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

// The phones' colours (android/app/src/main/res/values/themes.xml), and the flat button of ../windows.
var (
	black   = color.RGBA{0x10, 0x10, 0x12, 255}
	surface = color.RGBA{0x26, 0x26, 0x2A, 255}
	white   = color.RGBA{0xEC, 0xEA, 0xE7, 255}
	grey    = color.RGBA{0xAB, 0xA8, 0xA4, 255}
	faint   = color.RGBA{0x66, 0x64, 0x62, 255}
	orange  = color.RGBA{0xFF, 0x8C, 0x1A, 255}
	onOrang = color.RGBA{0x1F, 0x10, 0x00, 255}
	amber   = color.RGBA{0x3A, 0x2C, 0x1E, 255}
	red     = color.RGBA{0xFF, 0x6B, 0x5E, 255}
)

func rgb(c color.RGBA) walk.Color { return walk.RGB(c.R, c.G, c.B) }

func brush(c color.RGBA) Brush { return SolidColorBrush{Color: rgb(c)} }

func say(s string) func() string { return func() string { return s } }

// button is a flat dark button, or the orange one: Windows' own stay white on a dark window.
func button(assign **walk.CustomWidget, label func() string, back, ink color.RGBA, height int, f func()) Widget {
	if assign == nil {
		assign = new(*walk.CustomWidget)
	}
	act := func() {
		if (*assign).Enabled() {
			f()
		}
	}
	return CustomWidget{
		AssignTo: assign, MinSize: Size{Width: 90, Height: height}, MaxSize: Size{Height: height},
		Style: win.WS_TABSTOP, PaintMode: PaintBuffered, InvalidatesOnResize: true,
		Accessibility: Accessibility{Name: label(), Role: AccRolePushbutton},
		OnMouseUp: func(_, _ int, m walk.MouseButton) {
			if m == walk.LeftButton {
				act()
			}
		},
		OnKeyDown: func(k walk.Key) {
			if k == walk.KeyReturn || k == walk.KeySpace {
				act()
			}
		},
		PaintPixels: func(c *walk.Canvas, _ walk.Rectangle) error {
			w := *assign
			b, back, ink := w.ClientBoundsPixels(), back, ink
			if !w.Enabled() {
				back, ink = surface, faint
			}
			if err := fill(c, black, b, 0); err != nil {
				return err
			}
			if err := fill(c, back, b, w.IntFrom96DPI(12)); err != nil {
				return err
			}
			return c.DrawTextPixels(label(), w.Font(), rgb(ink), b, walk.TextCenter|walk.TextVCenter|walk.TextSingleLine|walk.TextEndEllipsis)
		},
	}
}

func fill(c *walk.Canvas, col color.RGBA, b walk.Rectangle, round int) error {
	br, err := walk.NewSolidColorBrush(rgb(col))
	if err != nil {
		return err
	}
	defer br.Dispose()
	if round == 0 {
		return c.FillRectanglePixels(br, b)
	}
	return c.FillRoundedRectanglePixels(br, b, walk.Size{Width: round, Height: round})
}

type ui struct {
	h *host

	w                              *walk.MainWindow
	head, det, whose, tip          *walk.Label
	list                           *walk.ListBox
	code                           *walk.ImageView
	add, edit, remove, copyIt, lan *walk.CustomWidget
	small                          *walk.Font
	tray                           *walk.NotifyIcon

	names []string
	rows  string
	seen  []visit
	open  bool // the home network
	told  bool // where the window goes
	away  bool // minimised
	full  walk.Size
	shown string // the link in the picture
	pic   *walk.Bitmap
	log   string
}

// The list's rows: a card with the name and what the device is doing.
func (u *ui) ItemHeightDependsOnWidth() bool { return false }
func (u *ui) DefaultItemHeight() int         { return u.w.IntFrom96DPI(58) }
func (u *ui) ItemHeight(_, _ int) int        { return u.DefaultItemHeight() }

func (u *ui) StyleItem(s *walk.ListItemStyle) {
	c, b, i := s.Canvas(), s.BoundsPixels(), s.Index()
	if c == nil || i < 0 || i >= len(u.seen) {
		return
	}
	px := u.w.IntFrom96DPI
	_ = fill(c, black, b, 0)
	b.Height -= px(6)
	back := surface
	if i == u.list.CurrentIndex() {
		back = amber
	}
	_ = fill(c, back, b, px(12))
	v, dot, line := u.seen[i], faint, "не подключено"
	if v.online() {
		dot, line = orange, fmt.Sprintf("на связи   ↓ %s   ↑ %s", size(v.Down), size(v.Up))
	}
	if br, err := walk.NewSolidColorBrush(rgb(dot)); err == nil {
		_ = c.FillEllipsePixels(br, walk.Rectangle{X: b.X + px(14), Y: b.Y + b.Height/2 - px(4), Width: px(9), Height: px(9)})
		br.Dispose()
	}
	b.X, b.Width = b.X+px(36), b.Width-px(46)
	const one = walk.TextSingleLine | walk.TextEndEllipsis | walk.TextNoPrefix
	_ = c.DrawTextPixels(v.Name, u.list.Font(), rgb(white), walk.Rectangle{X: b.X, Y: b.Y + px(6), Width: b.Width, Height: px(22)}, one)
	_ = c.DrawTextPixels(line, u.small, rgb(grey), walk.Rectangle{X: b.X, Y: b.Y + px(28), Width: b.Width, Height: px(20)}, one)
}

func window() error {
	name, _ := windows.UTF16PtrFromString(`Local\privetandrei-home`)
	if _, err := windows.CreateMutex(nil, false, name); err == windows.ERROR_ALREADY_EXISTS {
		class, _ := windows.UTF16PtrFromString(`\o/ Walk_MainWindow_Class \o/`)
		name, _ := windows.UTF16PtrFromString(title + " " + version)
		if w := win.FindWindow(class, name); w != 0 {
			show(w)
			return nil
		}
		return fmt.Errorf("Программа уже запущена. Её значок возле часов, он может быть спрятан за стрелкой.")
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

// show brings the window back from beside the clock.
func show(w win.HWND) {
	win.ShowWindow(w, win.SW_RESTORE)
	win.SetForegroundWindow(w)
}

// sized puts the minimised window beside the clock; the first time it says where it went.
func (u *ui) sized() {
	if !win.IsIconic(u.w.Handle()) {
		if u.away { // it comes back at its smallest
			u.away = false
			full := u.full
			u.w.Synchronize(func() { _ = u.w.SetSizePixels(full) })
			return
		}
		u.full = u.w.SizePixels()
		return
	}
	u.away = true
	if u.tray == nil || !win.IsWindowVisible(u.w.Handle()) {
		return
	}
	win.ShowWindow(u.w.Handle(), win.SW_HIDE)
	if !u.told {
		u.told = true
		_ = u.tray.ShowInfo(title, "Программа работает здесь. Нажмите на значок, чтобы открыть окно.")
	}
}

// inTray: without the icon the window stays on the taskbar.
func (u *ui) inTray(icon *walk.Icon) error {
	t, err := walk.NewNotifyIcon(u.w)
	if err != nil {
		return err
	}
	open, quit := walk.NewAction(), walk.NewAction()
	_ = open.SetText("Открыть")
	_ = quit.SetText("Закрыть программу")
	open.Triggered().Attach(func() { show(u.w.Handle()) })
	quit.Triggered().Attach(func() { _ = u.w.Close() })
	t.MouseUp().Attach(func(_, _ int, b walk.MouseButton) {
		if b == walk.LeftButton {
			show(u.w.Handle())
		}
	})
	if err = errors.Join(t.SetIcon(icon), t.ContextMenu().Actions().Add(open), t.ContextMenu().Actions().Add(quit), t.SetVisible(true)); err != nil {
		_ = t.Dispose()
		return err
	}
	u.tray = t
	return nil
}

func (u *ui) run() error {
	icon, err := walk.NewIconFromResourceId(1)
	if err != nil {
		return err
	}
	if u.small, err = walk.NewFont("Segoe UI", 9, 0); err != nil {
		return err
	}
	u.open = u.h.s.LAN
	text := func(l **walk.Label, s string, c color.RGBA, f Font) Label {
		return Label{AssignTo: l, Text: s, TextColor: rgb(c), Background: brush(black), Font: f}
	}
	plain, bold := Font{Family: "Segoe UI", PointSize: 10}, Font{Family: "Segoe UI Semibold", PointSize: 11}
	err = MainWindow{
		AssignTo: &u.w, Title: title + " " + version, Icon: icon, Background: brush(black),
		Size: Size{Width: 880, Height: 660}, MinSize: Size{Width: 840, Height: 620}, Font: plain,
		Layout: HBox{Margins: Margins{Left: 20, Top: 16, Right: 20, Bottom: 18}, Spacing: 22},
		Children: []Widget{
			Composite{Background: brush(black), Layout: VBox{MarginsZero: true, Spacing: 8}, MinSize: Size{Width: 330}, MaxSize: Size{Width: 330}, Children: []Widget{
				text(&u.head, "Запускается", white, Font{Family: "Segoe UI Semibold", PointSize: 17}),
				text(&u.det, "\u00a0\r\n\u00a0\r\n\u00a0", grey, plain),
				button(&u.add, say("+  Добавить устройство"), orange, onOrang, 42, u.addOne),
				ListBox{AssignTo: &u.list, Model: []string{}, ItemStyler: u, Background: brush(black), Font: bold,
					OnCurrentIndexChanged: func() { u.list.Invalidate(); u.draw() }, OnItemActivated: u.editOne, StretchFactor: 30, AlwaysConsumeSpace: true},
				Composite{Background: brush(black), Layout: HBox{MarginsZero: true, Spacing: 8}, MaxSize: Size{Height: 36}, Children: []Widget{
					button(&u.edit, say("Изменить"), surface, white, 36, u.editOne),
					button(&u.remove, say("Удалить"), surface, red, 36, u.removeOne),
				}},
				VSpacer{Size: 4},
				button(&u.lan, func() string {
					if u.open {
						return "✓  Домашняя сеть открыта"
					}
					return "Домашняя сеть закрыта"
				}, surface, white, 36, u.setLAN),
				text(new(*walk.Label), "Принтер, файлы, камеры и настройки роутера\r\nдля всех устройств из списка. Нажмите, чтобы\r\nоткрыть или закрыть.", grey, Font{Family: "Segoe UI", PointSize: 9}),
			}},
			Composite{Background: brush(black), Layout: VBox{MarginsZero: true, Spacing: 8}, StretchFactor: 1, Children: []Widget{
				text(&u.whose, " ", white, bold),
				ImageView{AssignTo: &u.code, Background: brush(black), Mode: ImageViewModeShrink, MinSize: Size{Width: 400, Height: 400}, StretchFactor: 30},
				text(&u.tip, "\u00a0\r\n\u00a0", grey, plain),
				Composite{Background: brush(black), Layout: HBox{MarginsZero: true, Spacing: 8}, MaxSize: Size{Height: 36}, Children: []Widget{
					button(&u.copyIt, say("Скопировать ссылку"), surface, white, 36, u.copyLink),
					button(nil, say("Скопировать лог"), surface, white, 36, u.copyLog),
				}},
			}},
		},
	}.Create()
	if err != nil {
		return err
	}
	dark := int32(1)
	_ = windows.DwmSetWindowAttribute(windows.HWND(u.w.Handle()), 20 /* DWMWA_USE_IMMERSIVE_DARK_MODE */, unsafe.Pointer(&dark), 4)
	win.SetWindowLong(u.list.Handle(), win.GWL_EXSTYLE, win.GetWindowLong(u.list.Handle(), win.GWL_EXSTYLE)&^win.WS_EX_CLIENTEDGE)
	win.SetWindowLong(u.list.Handle(), win.GWL_STYLE, win.GetWindowLong(u.list.Handle(), win.GWL_STYLE)&^win.WS_BORDER)
	if err := u.inTray(icon); err != nil {
		log.Printf("home: no icon beside the clock: %v", err)
	}
	u.full = u.w.SizePixels()
	u.w.SizeChanged().Attach(u.sized)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		err := u.h.run(ctx)
		done <- err
		if err != nil {
			log.Printf("home: %v", err)
			u.w.Synchronize(func() { show(u.w.Handle()); u.fail(err); _ = u.w.Close() })
		}
	}()
	u.w.Closing().Attach(func(canceled *bool, _ walk.CloseReason) {
		if u.anybody() && walk.MsgBox(u.w, title, "Закрыть программу? Подключённые устройства останутся без интернета.", walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != walk.DlgCmdYes {
			*canceled = true
			return
		}
		win.ShowWindow(u.w.Handle(), win.SW_HIDE)
		if u.tray != nil {
			_ = u.tray.Dispose()
		}
		stop()
		select { // out of the call before the end
		case <-done:
		case <-time.After(4 * time.Second):
		}
		os.Exit(0) // not through walk: it panics when a window is laid out while it goes
	})
	u.list.SetVisible(false)
	u.w.Synchronize(u.refresh)
	go func() {
		for range time.Tick(time.Second) {
			u.w.Synchronize(u.refresh)
		}
	}()
	u.w.Run()
	return nil
}

func (u *ui) anybody() bool {
	for _, v := range u.h.status().Seen {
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
	names := make([]string, 0, len(st.Seen))
	for _, v := range st.Seen {
		names = append(names, v.Name)
		if v.online() {
			online++
		}
	}
	switch {
	case !st.Ready && st.Fail != "":
		set(u.head, "Нет связи с VK")
		set(u.det, "Проверьте интернет. Программа пробует\r\nподключиться сама.\r\n\u00a0")
	case !st.Ready:
		set(u.head, "Подключается к VK")
		set(u.det, "Обычно это несколько секунд.\r\n\u00a0\r\n\u00a0")
	case len(names) == 0:
		set(u.head, "Дом готов")
		set(u.det, "Добавьте устройство и отсканируйте его код\r\nв приложении privet@ndrei на телефоне.\r\n\u00a0")
	default:
		set(u.head, fmt.Sprintf("Дом готов, на связи: %d", online))
		set(u.det, "Окно можно свернуть, но не закрывать.\r\nКомпьютер сам не уснёт, экран может\r\nпогаснуть. Крышку ноутбука не закрывайте.")
	}
	if u.tray != nil && u.tray.ToolTip() != u.head.Text() {
		_ = u.tray.SetToolTip(u.head.Text())
	}
	enable(u.add, st.Ready)
	if u.open != st.LAN {
		u.open = st.LAN
		_ = u.lan.Invalidate()
	}
	if !slices.Equal(names, u.names) {
		i := max(u.list.CurrentIndex(), 0)
		u.names = names
		_ = u.list.SetModel(names)
		u.list.SetVisible(len(names) > 0)
		_ = u.list.SetCurrentIndex(min(i, len(names)-1))
	}
	if rows := fmt.Sprint(st.Seen, online); rows != u.rows { // drawn anew only for news: it flickers
		u.rows = rows
		_ = u.list.Invalidate()
	}
	u.draw()
}

func enable(b *walk.CustomWidget, on bool) {
	if b.Enabled() != on {
		b.SetEnabled(on)
		_ = b.Invalidate()
	}
}

// picked is the device chosen in the list.
func (u *ui) picked() (visit, bool) {
	if i := u.list.CurrentIndex(); i >= 0 && i < len(u.seen) {
		return u.seen[i], true
	}
	return visit{}, false
}

// draw shows the chosen device's code; it is made anew when the PC's address has changed.
func (u *ui) draw() {
	v, ok := u.picked()
	link := ""
	if ok {
		link, _ = u.h.link(v.person)
	}
	enable(u.edit, ok)
	enable(u.remove, ok)
	enable(u.copyIt, link != "")
	if link != "" {
		set(u.whose, strings.ReplaceAll(v.Name, "&", "&&"))
		set(u.tip, "Отсканируйте этот код в приложении на телефоне.\r\nОдин код подходит одному устройству.")
	} else {
		set(u.whose, " ")
		set(u.tip, "\u00a0\r\n\u00a0")
	}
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

// askName asks for a device's name until f takes it or the user gives up.
func (u *ui) askName(head, name, button string, f func(name string) error) bool {
	var d *walk.Dialog
	var ok, cancel *walk.PushButton
	var in *walk.LineEdit
	res, err := Dialog{
		AssignTo: &d, Title: head, DefaultButton: &ok, CancelButton: &cancel, Background: brush(black),
		Font: Font{Family: "Segoe UI", PointSize: 10}, MinSize: Size{Width: 380, Height: 170},
		Layout: VBox{Margins: Margins{Left: 18, Top: 16, Right: 18, Bottom: 16}, Spacing: 10},
		Children: []Widget{
			Label{Text: "Как назвать устройство? Например, «Мамин телефон»", TextColor: rgb(white), Background: brush(black)},
			LineEdit{AssignTo: &in, Text: name, MaxLength: 40, Font: Font{Family: "Segoe UI", PointSize: 12}},
			VSpacer{},
			Composite{Background: brush(black), Layout: HBox{MarginsZero: true, Spacing: 8}, Children: []Widget{
				HSpacer{},
				PushButton{AssignTo: &ok, Text: button, OnClicked: func() {
					if err := f(in.Text()); err != nil {
						walk.MsgBox(d, title, err.Error(), walk.MsgBoxIconWarning)
						_ = in.SetFocus()
						return
					}
					d.Accept()
				}},
				PushButton{AssignTo: &cancel, Text: "Отмена", OnClicked: func() { d.Cancel() }},
			}},
		},
	}.Run(u.w)
	if err != nil {
		log.Printf("home: %v", err)
	}
	return res == walk.DlgCmdOK
}

func (u *ui) addOne() {
	if !u.askName("Новое устройство", "", "Добавить", func(name string) error { _, err := u.h.add(name); return err }) {
		return
	}
	u.refresh()
	_ = u.list.SetCurrentIndex(len(u.seen) - 1)
	u.draw()
}

func (u *ui) editOne() {
	if p, ok := u.picked(); ok && u.askName("Изменить устройство", p.Name, "Сохранить", func(name string) error { return u.h.rename(p.IP, name) }) {
		u.refresh()
	}
}

func (u *ui) removeOne() {
	p, ok := u.picked()
	if !ok || walk.MsgBox(u.w, title, "Удалить «"+p.Name+"»? Подключиться по его коду будет нельзя.", walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != walk.DlgCmdYes {
		return
	}
	if err := u.h.remove(p.IP); err != nil {
		u.fail(err)
	}
	u.refresh()
}

func (u *ui) setLAN() {
	if !u.open && walk.MsgBox(u.w, title, "Открыть домашнюю сеть? Все устройства из списка смогут заходить на принтер, в общие папки, на камеры и в настройки роутера.", walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) != walk.DlgCmdYes {
		return
	}
	if err := u.h.setLAN(!u.open); err != nil {
		u.fail(err)
	}
	u.refresh()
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
