package app

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// qrPNG is a picture of a QR code for each of texts, side by side.
func qrPNG(t *testing.T, texts ...string) []byte {
	t.Helper()
	const side = 260
	pic := image.NewGray(image.Rect(0, 0, side*len(texts)+40, side+40))
	draw.Draw(pic, pic.Bounds(), image.White, image.Point{}, draw.Src)
	for i, text := range texts {
		m, err := qrcode.NewQRCodeWriter().Encode(text, gozxing.BarcodeFormat_QR_CODE, side, side, nil)
		if err != nil {
			t.Fatal(err)
		}
		for y := range side {
			for x := range side {
				if m.Get(x, y) {
					pic.SetGray(20+i*side+x, 20+y, color.Gray{})
				}
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, pic); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A picture dropped on the QR tab is read for every code in it, and the
// nodes they hold are added as links pasted are.
func TestQRDrop(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	tt := tester(a)
	defer tt.Close()
	path := filepath.Join(t.TempDir(), "codes.png")
	if err := os.WriteFile(path, qrPNG(t, link("东京 01", "jp1.example.com"), link("首尔", "kr.example.com")), 0o600); err != nil {
		t.Fatal(err)
	}

	must(t, tt.Click("添加节点"))
	must(t, tt.Click("二维码图片"))
	zone, ok := tt.Find("拖入二维码图片")
	if !ok {
		t.Fatal("no drop zone")
	}
	tt.DropFiles(ui.Point{X: zone.X + zone.W/2, Y: zone.Y + zone.H/2}, path)
	frame(t, tt, "qr-dropped")
	must(t, tt.Click("添加 2 个节点"))
	if ns := manualNodes(a); len(ns) != 2 {
		t.Fatalf("nodes %+v", a.nodes.Peek())
	}
}

// ⌘V on the QR tab reads the clipboard's picture, and says so when there
// is none; on the paste tab it still pastes text into its box.
func TestQRPaste(t *testing.T) {
	_, undo := fakes()
	defer undo()
	var picture []byte
	defer swap(&clipboardPicture, func() []byte { return picture })()
	a := newApp()
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("添加节点"))
	must(t, tt.Click("二维码图片"))
	tt.Key(ui.Cmd, ui.KeyV)
	if !tt.HasText("剪贴板里没有图片") {
		t.Fatalf("texts %q", tt.Texts())
	}
	picture = qrPNG(t, link("东京 01", "jp1.example.com"))
	tt.Key(ui.Cmd, ui.KeyV)
	if !tt.HasText("识别到 1 个新节点") {
		t.Fatalf("texts %q", tt.Texts())
	}

	must(t, tt.Click("粘贴链接"))
	must(t, tt.Click("分享链接"))
	tt.SetClipboard(link("首尔", "kr.example.com"))
	tt.Key(ui.Cmd, ui.KeyV)
	must(t, tt.Click("添加 1 个节点"))
	if ns := manualNodes(a); len(ns) != 1 || ns[0].Name != "首尔" {
		t.Errorf("the paste tab did not paste the text: nodes %+v", ns)
	}
}
