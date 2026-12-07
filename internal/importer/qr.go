package importer

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // pictures as screenshots and saved images come
	_ "image/jpeg"
	_ "image/png"

	"github.com/makiuchi-d/gozxing"
	multiqr "github.com/makiuchi-d/gozxing/multi/qrcode"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// ErrNoQR is a picture with no QR code in it.
var ErrNoQR = errors.New("图片里没有识别到二维码")

// DecodeQR reads the QR codes in a picture (PNG, JPEG or GIF), every one
// of them: an airport's page may show several nodes' codes side by side.
// What they say goes to Parse, as links pasted do.
func DecodeQR(data []byte) ([]string, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("无法读取图片：%w", err)
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return nil, fmt.Errorf("无法读取图片：%w", err)
	}
	hints := map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true}
	var texts []string
	seen := map[string]bool{}
	add := func(r *gozxing.Result) {
		if t := r.GetText(); t != "" && !seen[t] {
			seen[t] = true
			texts = append(texts, t)
		}
	}
	if rs, err := multiqr.NewQRCodeMultiReader().DecodeMultiple(bmp, hints); err == nil {
		for _, r := range rs {
			add(r)
		}
	}
	// One code alone the single reader finds where the other may not.
	if len(texts) == 0 {
		if r, err := qrcode.NewQRCodeReader().Decode(bmp, hints); err == nil {
			add(r)
		}
	}
	if len(texts) == 0 {
		return nil, ErrNoQR
	}
	return texts, nil
}
