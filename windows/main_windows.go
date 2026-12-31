// SPDX-License-Identifier: MIT

// privet@ndrei for Windows, a trial: one window with the server, the button and the log.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"
	"unsafe"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"

	"github.com/cacggghp/vk-turn-proxy/android/bridge"
)

var version = "dev" // -ldflags "-X main.version=…"

//go:embed wintun.dll
var wintunDLL []byte

// The phones' colours (android/app/src/main/res/values/themes.xml).
var (
	black   = color.RGBA{0x10, 0x10, 0x12, 255}
	surface = color.RGBA{0x26, 0x26, 0x2A, 255}
	white   = color.RGBA{0xEC, 0xEA, 0xE7, 255}
	grey    = color.RGBA{0xAB, 0xA8, 0xA4, 255}
	orange  = color.RGBA{0xFF, 0x8C, 0x1A, 255}
	onOrang = color.RGBA{0x1F, 0x10, 0x00, 255}
	amber   = color.RGBA{0x3A, 0x2C, 0x1E, 255}
	onAmber = color.RGBA{0xFF, 0xB8, 0x70, 255}
	red     = color.RGBA{0xFF, 0x6B, 0x5E, 255}
)

func rgb(c color.RGBA) walk.Color { return walk.RGB(c.R, c.G, c.B) }

func brush(c color.RGBA) Brush { return SolidColorBrush{Color: rgb(c)} }

func main() {
	if err := run(); err != nil {
		walk.MsgBox(nil, "privet@ndrei", err.Error(), walk.MsgBoxIconError)
		os.Exit(1)
	}
}

func run() error {
	name, _ := windows.UTF16PtrFromString(`Global\privetandrei`)
	if _, err := windows.CreateMutex(nil, false, name); err == windows.ERROR_ALREADY_EXISTS {
		return fmt.Errorf("privet@ndrei уже запущен. Найдите его окно на панели задач.")
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(config, "privetandrei")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	logPath := filepath.Join(dir, "log.txt")
	if fi, err := os.Stat(logPath); err == nil && fi.Size() > 2_000_000 {
		_ = os.Remove(logPath)
	}
	if err := bridge.SetLogFile(logPath); err != nil {
		return err
	}
	if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		_ = debug.SetCrashOutput(f, debug.CrashOptions{}) // a window program has nowhere else to say it
		_ = f.Close()
	}
	v := windows.RtlGetVersion()
	log.Printf("app: privet@ndrei for Windows %s on Windows %d.%d.%d", version, v.MajorVersion, v.MinorVersion, v.BuildNumber)
	if err := unpackDriver(); err != nil {
		return fmt.Errorf("Рядом с программой не удалось сохранить файл wintun.dll: %v.\n\nПоложите программу в обычную папку, например на рабочий стол.", err)
	}
	u := &ui{e: newEngine(dir), log: logPath, chosen: filepath.Join(dir, "server.txt")}
	return u.run()
}

// unpackDriver puts WireGuard's signed network driver library beside the program, the only
// place besides System32 it is looked for.
func unpackDriver() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	path := filepath.Join(filepath.Dir(exe), "wintun.dll")
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, wintunDLL) {
		return nil
	}
	return os.WriteFile(path, wintunDLL, 0o644)
}

type ui struct {
	e           *engine
	log, chosen string

	w                       *walk.MainWindow
	server, power, vk, dion *walk.CustomWidget
	ways                    *walk.Composite
	action, head, det, stat *walk.Label
	text                    *walk.TextEdit
	icon                    [3]*walk.Bitmap // off, connecting, on

	shown      string // the log as the window has it
	lastActive time.Time
	closing    bool
	redraw     bool
	switching  bool // a way was switched: the VPN is stopping to start again
}

func (u *ui) run() error {
	bold := Font{Family: "Segoe UI", PointSize: 11, Bold: true}
	var icon Property
	if i, err := walk.NewIconFromResourceId(1); err == nil { // the one go-winres put in
		icon = i
	}
	err := MainWindow{
		AssignTo:   &u.w,
		Title:      "privet@ndrei " + version,
		Icon:       icon,
		Size:       Size{Width: 440, Height: 720},
		MinSize:    Size{Width: 400, Height: 600},
		Background: brush(black),
		Font:       Font{Family: "Segoe UI", PointSize: 10},
		Layout:     VBox{Margins: Margins{Left: 18, Top: 14, Right: 18, Bottom: 16}, Spacing: 8},
		Children: []Widget{
			u.button(&u.server, func() string { return u.serverLabel() + "   ▾" }, "Сервер", 44, u.pickServer),
			VSpacer{Size: 4},
			Composite{
				Background: brush(black), Layout: HBox{MarginsZero: true}, MaxSize: Size{Height: 150},
				Children: []Widget{HSpacer{}, CustomWidget{
					AssignTo: &u.power, MinSize: Size{Width: 150, Height: 150}, MaxSize: Size{Width: 150, Height: 150},
					Style: win.WS_TABSTOP, PaintMode: PaintBuffered, PaintPixels: u.paintPower,
					Accessibility: Accessibility{Name: "Подключить или отключить", Role: AccRolePushbutton},
					OnMouseUp:     func(_, _ int, b walk.MouseButton) { u.press(b, u.toggle) },
					OnKeyDown:     onKey(u.toggle),
				}, HSpacer{}},
			},
			Label{AssignTo: &u.action, Text: "Подключить", TextAlignment: AlignCenter, TextColor: rgb(grey), Background: brush(black)},
			Label{AssignTo: &u.head, Text: "Отключено", TextAlignment: AlignCenter, TextColor: rgb(white), Background: brush(black), Font: Font{Family: "Segoe UI Semibold", PointSize: 18}},
			Label{AssignTo: &u.det, Text: " \r\n \r\n ", TextAlignment: AlignCenter, TextColor: rgb(grey), Background: brush(black)},
			Label{AssignTo: &u.stat, Text: " ", TextAlignment: AlignCenter, TextColor: rgb(grey), Background: brush(black)},
			Composite{
				AssignTo: &u.ways, Visible: false,
				Background: brush(black), Layout: HBox{MarginsZero: true, Spacing: 8}, MaxSize: Size{Height: 36},
				Children: []Widget{
					u.way(&u.vk, "VK", "vk"),
					u.way(&u.dion, "DION", "dion"),
				},
			},
			Composite{
				Background: brush(black), Layout: HBox{MarginsZero: true, Spacing: 8}, MaxSize: Size{Height: 30},
				Children: []Widget{
					Label{Text: "Лог", TextColor: rgb(white), Background: brush(black), Font: bold},
					HSpacer{},
					u.button(nil, say("Скопировать"), "Скопировать лог", 30, u.copyLog),
					u.button(nil, say("Очистить"), "Очистить лог", 30, u.clearLog),
				},
			},
			TextEdit{AssignTo: &u.text, ReadOnly: true, VScroll: true, MaxLength: 200_000, TextColor: rgb(grey),
				Background: brush(surface), Font: Font{Family: "Consolas", PointSize: 8}, StretchFactor: 1},
		},
	}.Create()
	if err != nil {
		return err
	}
	dark := int32(1)
	_ = windows.DwmSetWindowAttribute(windows.HWND(u.w.Handle()), 20 /* DWMWA_USE_IMMERSIVE_DARK_MODE */, unsafe.Pointer(&dark), 4)

	win.SetWindowLong(u.text.Handle(), win.GWL_EXSTYLE, win.GetWindowLong(u.text.Handle(), win.GWL_EXSTYLE)&^win.WS_EX_CLIENTEDGE)

	u.w.Closing().Attach(func(canceled *bool, _ walk.CloseReason) {
		if !u.e.state().Running {
			return
		}
		*canceled = true // the network goes back first
		if u.closing {
			return
		}
		u.closing = true
		go func() {
			u.e.stop()
			u.w.Synchronize(func() { walk.App().Exit(0) })
		}()
	})
	u.w.Synchronize(u.refresh) // once the window is there
	go func() {
		for range time.Tick(time.Second) {
			u.w.Synchronize(u.refresh)
		}
	}()
	u.w.Run()
	return nil
}

func say(s string) func() string { return func() string { return s } }

func onKey(f func()) walk.KeyEventHandler {
	return func(k walk.Key) {
		if k == walk.KeyReturn || k == walk.KeySpace {
			f()
		}
	}
}

func (u *ui) press(b walk.MouseButton, f func()) {
	if b == walk.LeftButton {
		f()
	}
}

func (u *ui) way(assign **walk.CustomWidget, name, key string) Widget {
	b := u.button(assign, func() string { return u.wayLabel(name) }, "Путь через "+name, 36, func() { u.switchWay(key) }).(CustomWidget)
	b.MaxSize.Width = 0 // the two share the row
	return b
}

// button is a flat dark button: Windows' own stay white on a dark window.
func (u *ui) button(assign **walk.CustomWidget, label func() string, name string, height int, f func()) Widget {
	if assign == nil {
		assign = new(*walk.CustomWidget)
	}
	b := CustomWidget{
		AssignTo: assign, MinSize: Size{Width: 106, Height: height}, MaxSize: Size{Height: height},
		Style: win.WS_TABSTOP, PaintMode: PaintBuffered, InvalidatesOnResize: true,
		Accessibility: Accessibility{Name: name, Role: AccRolePushbutton},
		OnMouseUp:     func(_, _ int, m walk.MouseButton) { u.press(m, f) },
		OnKeyDown:     onKey(f),
		PaintPixels: func(c *walk.Canvas, _ walk.Rectangle) error {
			b := (*assign).ClientBoundsPixels()
			if err := fill(c, black, b, 0); err != nil {
				return err
			}
			if err := fill(c, surface, b, (*assign).IntFrom96DPI(12)); err != nil {
				return err
			}
			return c.DrawTextPixels(label(), (*assign).Font(), rgb(white), b, walk.TextCenter|walk.TextVCenter|walk.TextSingleLine|walk.TextEndEllipsis)
		},
	}
	if height < 40 { // the small ones keep their width
		b.MaxSize.Width = 106
	}
	return b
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

func (u *ui) paintPower(c *walk.Canvas, _ walk.Rectangle) error {
	b := u.power.ClientBoundsPixels()
	size := min(b.Width, b.Height)
	st, i := u.e.state(), 0
	switch {
	case st.Connected && !u.lost(st):
		i = 2
	case st.Running:
		i = 1
	}
	if u.icon[i] == nil || u.icon[i].Size().Width != u.power.IntTo96DPI(size) {
		disc, sign := [3]color.RGBA{surface, amber, orange}[i], [3]color.RGBA{grey, onAmber, onOrang}[i]
		bmp, err := walk.NewBitmapFromImageForDPI(powerButton(size, black, disc, sign), u.power.DPI())
		if err != nil {
			return err
		}
		if u.icon[i] != nil {
			u.icon[i].Dispose()
		}
		u.icon[i] = bmp
	}
	if err := fill(c, black, b, 0); err != nil {
		return err
	}
	return c.DrawImagePixels(u.icon[i], walk.Point{X: (b.Width - size) / 2, Y: (b.Height - size) / 2})
}

func (u *ui) lost(st state) bool {
	return st.Connected && (st.NetworkDown || time.Since(u.lastActive) > 5*time.Second)
}

func (u *ui) refresh() {
	st, c := u.e.state(), stats()
	if !st.Connected || c.Active > 0 {
		u.lastActive = time.Now()
	}
	lost := u.lost(st)
	head, detail, col := st.Status, st.Detail, white
	switch {
	case lost:
		head, detail = "Связи нет", "Туннель восстановится сам.\r\nЕсли это надолго, проверьте интернет."
	case st.Connected:
		col = orange
	case st.Failed:
		col = red
	case !st.Running && u.current() == "":
		detail = "Скопируйте ссылку privetandrei:// и нажмите\r\nна кнопку сервера вверху."
	}
	setText(u.head, head)
	u.head.SetTextColor(rgb(col))
	detail = wrap(sentence(detail), 58)
	for strings.Count(detail, "\n") < 2 { // always three lines: nothing below jumps
		detail += "\r\n "
	}
	if u.redraw { // the text before had another height: what it covered is not painted by itself
		win.RedrawWindow(u.w.Handle(), nil, 0, win.RDW_INVALIDATE|win.RDW_ERASE|win.RDW_ALLCHILDREN)
	}
	u.redraw = u.det.Text() != detail
	setText(u.det, detail)
	action := "Подключить"
	if st.Running {
		action = "Отключить"
	}
	setText(u.action, action)
	line := " "
	if st.Connected {
		line = fmt.Sprintf("Соединений %d  ·  %s  ·  ↑ %s  ↓ %s", c.Active, duration(time.Since(st.Since)), size(c.Tx), size(c.Rx))
	}
	setText(u.stat, line)
	if on := u.advanced(); on != u.ways.Visible() {
		u.ways.SetVisible(on)
	}
	_ = u.vk.Invalidate()
	_ = u.dion.Invalidate()
	_ = u.power.Invalidate()
	u.showLog()
}

func setText(l *walk.Label, s string) {
	if s == "" {
		s = " "
	}
	if l.Text() != s {
		_ = l.SetText(s)
	}
}

func (u *ui) toggle() {
	if u.closing || u.switching {
		return
	}
	if u.e.state().Running {
		go u.e.stop()
	} else if s := u.current(); s != "" {
		u.lastActive = time.Now()
		u.e.start(s)
	} else {
		u.paste()
	}
	u.refresh()
}

// The servers.

func (u *ui) current() string {
	all := u.e.servers()
	if raw, err := os.ReadFile(u.chosen); err == nil && slices.Contains(all, string(raw)) {
		return string(raw)
	}
	if len(all) > 0 {
		return all[0]
	}
	return ""
}

func (u *ui) choose(name string) {
	if err := os.WriteFile(u.chosen, []byte(name), 0o600); err != nil {
		log.Printf("app: %v", err)
	}
	_ = u.server.Invalidate()
	u.refresh()
}

func (u *ui) serverLabel() string {
	if s := u.current(); s != "" {
		return s
	}
	return "Добавить сервер"
}

func (u *ui) pickServer() {
	menu, err := walk.NewMenu()
	if err != nil {
		return
	}
	add := func(text string, checked, enabled bool, f func()) {
		a := walk.NewAction()
		_ = a.SetText(strings.ReplaceAll(text, "&", "&&"))
		_ = a.SetChecked(checked)
		_ = a.SetEnabled(enabled)
		a.Triggered().Attach(f)
		_ = menu.Actions().Add(a)
	}
	idle, cur := !u.e.state().Running, u.current()
	for _, s := range u.e.servers() {
		add(s, s == cur, idle, func() { u.choose(s) })
	}
	if cur != "" {
		_ = menu.Actions().Add(walk.NewSeparatorAction())
	}
	add("Вставить ссылку из буфера", false, idle, u.paste)
	if cur != "" {
		add("Удалить «"+cur+"»…", false, idle, func() { u.remove(cur) })
		_ = menu.Actions().Add(walk.NewSeparatorAction())
		for _, name := range []string{"VK", "DION"} {
			label, on := strings.CutPrefix(u.wayLabel(name), "✓ ")
			add("Путь "+label, on, true, func() { u.switchWay(strings.ToLower(name)) })
		}
		add("Настроить пути…", false, true, u.askWays)
		add("Пути VK и DION на главном экране", u.advanced(), true, u.setAdvanced)
	}
	u.server.SetContextMenu(menu)
	var r win.RECT
	win.GetWindowRect(u.server.Handle(), &r)
	win.SendMessage(u.server.Handle(), win.WM_CONTEXTMENU, uintptr(u.server.Handle()), uintptr(win.MAKELONG(uint16(r.Left), uint16(r.Bottom))))
	u.server.SetContextMenu(nil)
}

// advanced: the two ways are buttons on the main screen; otherwise they are in the server's menu only.
func (u *ui) advanced() bool {
	_, err := os.Stat(u.chosen + ".advanced")
	return err == nil
}

func (u *ui) setAdvanced() {
	var err error
	if u.advanced() {
		err = os.Remove(u.chosen + ".advanced")
	} else {
		err = os.WriteFile(u.chosen+".advanced", nil, 0o600)
	}
	if err != nil {
		log.Printf("app: %v", err)
	}
	u.refresh()
}

// wayLabel is one way to the server on its button: is it on, and how many connections go through it.
func (u *ui) wayLabel(name string) string {
	w, c := u.e.transports(u.current()), stats()
	on, n := w.VK, c.Active-c.DION
	if name == "DION" {
		on, n = w.DION, c.DION
	}
	switch {
	case !on:
		return name + ": выключен"
	case name == "DION" && !w.Room:
		return "DION: не настроен"
	case u.e.state().Connected:
		return fmt.Sprintf("✓ %s: %d", name, n)
	}
	return "✓ " + name
}

// switchWay turns a way on or off.
func (u *ui) switchWay(name string) {
	if u.closing || u.switching {
		return
	}
	w := u.e.transports(u.current())
	on := w.VK
	if name == "dion" {
		on = w.DION
		if on && !w.Room {
			u.tell("Для этого сервера DION не настроен. Попросите у владельца сервера новую ссылку или впишите свою комнату DION: кнопка сервера вверху, «Настроить пути…».", walk.MsgBoxIconInformation)
			return
		}
	}
	state := map[bool]string{true: "off", false: "on"}[on]
	u.change(func(b string) (string, error) { return bridge.SetTransport(b, u.current(), name, state) })
}

// askWays asks how many connections the server opens over each way, and for another DION room.
func (u *ui) askWays() {
	server := u.current()
	w := u.e.transports(server)
	var d *walk.Dialog
	var ok, cancel *walk.PushButton
	var vk, dion *walk.NumberEdit
	var room *walk.LineEdit
	var nVK, nDION int // read while the window is there
	var link string
	has := "Своя комната DION, https://dion.vc/event/… (необязательно):"
	if w.Room { // never which one: it is its owner's
		has = "Комната DION уже задана, но не показывается. Чтобы заменить её, вставьте ссылку на свою:"
	}
	res, err := Dialog{
		AssignTo: &d, Title: "Пути VK и DION", DefaultButton: &ok, CancelButton: &cancel,
		Font: Font{Family: "Segoe UI", PointSize: 10}, MinSize: Size{Width: 400, Height: 240}, Layout: Grid{Columns: 2},
		Children: []Widget{
			Label{Text: "Соединений через VK, от 1 до 120 (обычно 30)"}, NumberEdit{AssignTo: &vk, Value: float64(w.VKConns), MinValue: 1, MaxValue: 120},
			Label{Text: "Соединений через DION, от 1 до 32 (обычно 8)"}, NumberEdit{AssignTo: &dion, Value: float64(w.DIONConns), MinValue: 1, MaxValue: 32},
			TextLabel{Text: has, ColumnSpan: 2}, LineEdit{AssignTo: &room, ColumnSpan: 2},
			PushButton{AssignTo: &ok, Text: "Сохранить", OnClicked: func() {
				nVK, nDION, link = int(vk.Value()), int(dion.Value()), strings.TrimSpace(room.Text())
				d.Accept()
			}},
			PushButton{AssignTo: &cancel, Text: "Отмена", OnClicked: func() { d.Cancel() }},
		},
	}.Run(u.w)
	if err != nil {
		log.Printf("app: %v", err)
	}
	if res != walk.DlgCmdOK || u.closing || u.switching {
		return
	}
	u.change(func(b string) (string, error) {
		raw, err := bridge.SetConns(b, server, "vk", fmt.Sprint(nVK))
		raw, err = then(raw, err, func(b string) (string, error) { return bridge.SetConns(b, server, "dion", fmt.Sprint(nDION)) })
		if link != "" {
			raw, err = then(raw, err, func(b string) (string, error) { return bridge.SetRoom(b, server, link) })
		}
		return raw, err
	})
}

// then makes one more edit of what the last one gave.
func then(raw string, err error, f func(backup string) (string, error)) (string, error) {
	var out struct{ Backup string }
	if err == nil {
		err = json.Unmarshal([]byte(raw), &out)
	}
	if err != nil {
		return "", err
	}
	return f(out.Backup)
}

// change edits what the VPN reads at its start; one that is on reconnects.
func (u *ui) change(f func(string) (string, error)) {
	if _, err := u.e.edit(f); err != nil {
		u.tell(sentence(err.Error())+".", walk.MsgBoxIconWarning)
		return
	}
	if u.e.state().Running {
		u.switching = true
		go func() {
			u.e.stop()
			u.w.Synchronize(func() {
				u.switching = false
				if !u.closing {
					u.toggle()
				}
			})
		}()
	}
	u.refresh()
}

func (u *ui) paste() {
	link, err := walk.Clipboard().Text()
	if err != nil || strings.TrimSpace(link) == "" {
		u.tell("В буфере нет ссылки. Скопируйте ссылку, которая начинается с privetandrei://, и нажмите ещё раз.", walk.MsgBoxIconWarning)
		return
	}
	before := len(u.e.servers())
	summary, err := u.e.edit(func(b string) (string, error) { return bridge.ApplyLink(b, link) })
	if err != nil {
		u.tell("Ссылка не подошла: "+err.Error()+".", walk.MsgBoxIconWarning)
		return
	}
	if all := u.e.servers(); len(all) > before { // the same link again renews its server
		u.choose(all[len(all)-1])
	}
	u.tell(summary, walk.MsgBoxIconInformation)
}

func (u *ui) remove(name string) {
	if walk.MsgBox(u.w, "privet@ndrei", "Удалить сервер «"+name+"»?", walk.MsgBoxYesNo|walk.MsgBoxIconQuestion|walk.MsgBoxDefButton2) != walk.DlgCmdYes {
		return
	}
	if _, err := u.e.edit(func(b string) (string, error) { return bridge.DeleteServer(b, name) }); err != nil {
		u.tell(err.Error(), walk.MsgBoxIconError)
	}
	_ = u.server.Invalidate()
	u.refresh()
}

func (u *ui) tell(s string, icon walk.MsgBoxStyle) { walk.MsgBox(u.w, "privet@ndrei", s, icon) }

// The log.

// showLog follows the end of the file, and stands still while the user reads further up.
func (u *ui) showLog() {
	if u.shown == "" {
		u.setLog(tail(u.log, 30_000))
		return
	}
	si := win.SCROLLINFO{FMask: win.SIF_ALL}
	si.CbSize = uint32(unsafe.Sizeof(si))
	if win.GetScrollInfo(u.text.Handle(), win.SB_VERT, &si) && si.NPage > 0 && si.NPos+int32(si.NPage) < si.NMax {
		return
	}
	u.setLog(tail(u.log, 30_000))
}

func (u *ui) setLog(t string) {
	if t == u.shown {
		return
	}
	_ = u.text.SetText(strings.ReplaceAll(t, "\n", "\r\n"))
	end := u.text.TextLength()
	u.text.SetTextSelection(end, end)
	u.text.ScrollToCaret()
	u.shown = t
}

func tail(path string, most int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return ""
	}
	from := max(fi.Size()-most, 0)
	raw, _ := io.ReadAll(io.NewSectionReader(f, from, most))
	s := string(raw)
	if from > 0 {
		_, s, _ = strings.Cut(s, "\n")
	}
	return strings.ToValidUTF8(s, "")
}

func (u *ui) copyLog() {
	if err := walk.Clipboard().SetText(tail(u.log, 2_000_000)); err != nil {
		u.tell("Не скопировалось: "+err.Error(), walk.MsgBoxIconError)
		return
	}
	u.tell("Лог скопирован. Его можно вставить в сообщение.", walk.MsgBoxIconInformation)
}

// clearLog empties the file and does not delete it: the core keeps it open and appends.
func (u *ui) clearLog() {
	if walk.MsgBox(u.w, "privet@ndrei", "Очистить лог?", walk.MsgBoxYesNo|walk.MsgBoxIconQuestion|walk.MsgBoxDefButton2) != walk.DlgCmdYes {
		return
	}
	if err := os.Truncate(u.log, 0); err != nil {
		u.tell(err.Error(), walk.MsgBoxIconError)
	}
	u.setLog(tail(u.log, 30_000))
}
