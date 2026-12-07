package app

import (
	"errors"
	"os"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/importer"
)

// The add dialog's tab for QR codes: a picture dropped, chosen or pasted
// is read for its codes, whose links are read as links pasted are.

// openPictures asks for pictures to read; tests swap it. The dialog waits
// for the user, so it is asked off the main thread.
var openPictures = func() ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:    "选择二维码图片",
		Multiple: true,
		Filters:  []mygo.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "gif"}}},
	})
}

// clipboardPicture is the picture on the clipboard as PNG, nil for none;
// tests swap it.
var clipboardPicture = func() []byte { return mygo.Clipboard.ReadImage() }

var dropZone = s.Of(s.Width(s.Fill), s.Height(150), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Radius(10),
	s.BorderWidth(1.5), s.BorderStyle(s.Dashed), s.BorderColor(pal.line), s.Background(pal.well), fadeColors)

// qrTake reads pictures for their codes; what they hold replaces what was
// read before.
func (a *app) qrTake(pictures [][]byte) {
	var texts []string
	var errs []error
	for _, p := range pictures {
		t, err := importer.DecodeQR(p)
		texts = append(texts, t...)
		if err != nil {
			errs = append(errs, err)
		}
	}
	if len(texts) == 0 {
		a.qrFailed.Set(errors.Join(errs...).Error())
		a.qrLinks.Set("")
		return
	}
	a.qrFailed.Set("")
	a.qrLinks.Set(strings.Join(texts, "\n"))
}

// qrFiles reads the pictures at paths.
func (a *app) qrFiles(paths []string) {
	var pictures [][]byte
	for _, p := range paths {
		if b, err := os.ReadFile(p); err == nil {
			pictures = append(pictures, b)
		}
	}
	if len(pictures) == 0 {
		a.qrFailed.Set("无法读取这些文件")
		return
	}
	a.qrTake(pictures)
}

// qrPaste reads the picture on the clipboard.
func (a *app) qrPaste() {
	p := clipboardPicture()
	if p == nil {
		a.qrFailed.Set("剪贴板里没有图片：先截图（或复制图片），再粘贴")
		return
	}
	a.qrTake([][]byte{p})
}

// qrChoose asks for pictures with the system's dialog, which waits for the
// user off the main thread.
func (a *app) qrChoose() {
	c := ui.Current()
	background(func() {
		paths, err := openPictures()
		c.Post(func() {
			if err != nil {
				a.qrFailed.Set(err.Error())
				return
			}
			if len(paths) > 0 {
				a.qrFiles(paths)
			}
		})
	})
}

func (a *app) qrTab() {
	over := ui.NewSignal(false)
	read := a.readLinks(a.qrLinks.Get)
	ui.Column().Style(s.Gap(10), s.PaddingTop(12)).Children(func() {
		ui.Column().Style(dropZone, s.Dynamic(func() s.Attr {
			if over.Get() {
				return s.Of(s.BorderColor(pal.accent), s.Background(pal.toggled))
			}
			return s.Attr{}
		})).Label("拖入二维码图片").OnFileDrop(a.qrFiles).OnFileDragOver(over.Set).Children(func() {
			ui.Text("把二维码图片拖到这里").Style(titleText, s.FontSize(14))
			ui.Text("也可以选择图片文件，或者截图后粘贴（⌘V / Ctrl V）。").Style(noteText)
			ui.Row().Style(s.Gap(8), s.MarginTop(4)).Children(func() {
				ui.Button("选择图片…").OnClick(a.qrChoose)
				ui.Button("粘贴截图").OnClick(a.qrPaste)
			})
		})
		ui.Show(func() bool { return a.qrFailed.Get() != "" }, func() { ui.Text(a.qrFailed.Get).Style(errorText) })
		ui.Show(func() bool { return a.qrLinks.Get() != "" }, func() {
			ui.Text(func() string { return pasteSummary(read.Get()) }).Style(noteText)
		})
		a.linksFoot(read)
	})
}
