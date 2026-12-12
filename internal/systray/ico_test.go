package systray

import (
	"bytes"
	"image/png"
	"testing"
)

// Ловит: сторона значка выбирается не из 16, 20, 24, 32 (Windows при 125 % просит 20 px и
// растягивает 16 мыльно) или меньше нужной.
func TestPickSide(t *testing.T) {
	cases := map[int]int{0: 16, 1: 16, 16: 16, 17: 20, 20: 20, 21: 24, 24: 24, 25: 32, 28: 32, 32: 32, 48: 32, 256: 32}
	for px, want := range cases {
		if got := PickSide(px); got != want {
			t.Errorf("PickSide(%d) = %d, ждали %d", px, got, want)
		}
	}
}

// Ловит (П7): размер значка не по масштабу экрана: 100 % — 16, 125 % — 20, 150 % — 24,
// 175 % и 200 % — 32; системная метрика 0 (сбой) не даёт значок 16 при 150 %; меньшая из двух
// оценок не выигрывает.
func TestIconSideFor(t *testing.T) {
	cases := []struct{ sm, dpi, want int }{
		{16, 96, 16}, {20, 120, 20}, {24, 144, 24}, {28, 168, 32}, {32, 192, 32},
		{0, 120, 20}, {0, 144, 24}, {-1, 96, 16}, {0, 0, 16}, {16, 144, 24}, {24, 96, 24}, {40, 240, 32},
	}
	for _, c := range cases {
		if got := IconSideFor(c.sm, c.dpi); got != c.want {
			t.Errorf("IconSideFor(%d, %d) = %d, ждали %d", c.sm, c.dpi, got, c.want)
		}
	}
}

// Ловит: из ICO достаётся не та картинка (для CreateIconFromResourceEx нужна ровно одна,
// нужной стороны, целым PNG).
func TestICOImageReturnsRequestedSide(t *testing.T) {
	ico, err := BuildICO("85", ToneGreen)
	if err != nil {
		t.Fatal(err)
	}
	for _, side := range IconSides {
		data, err := ICOImage(ico, side)
		if err != nil {
			t.Fatalf("сторона %d: %v", side, err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("сторона %d: это не PNG: %v", side, err)
		}
		if b := img.Bounds(); b.Dx() != side || b.Dy() != side {
			t.Fatalf("сторона %d: картинка %dx%d", side, b.Dx(), b.Dy())
		}
		want := RenderIcon("85", ToneGreen, side)
		if !sameNRGBA(img, want) {
			t.Fatalf("сторона %d: пиксели не совпали с RenderIcon", side)
		}
	}
	if _, err := ICOImage(ico, 48); err == nil {
		t.Fatal("картинки 48 в наборе нет, ждали ошибку")
	}
}

func TestICOImageRejectsBrokenFiles(t *testing.T) {
	good, err := BuildICO("1ч", ToneBlue)
	if err != nil {
		t.Fatal(err)
	}
	bad := map[string][]byte{
		"пустой":           nil,
		"короче заголовка": {0, 0, 1},
		"не ICO":           append([]byte{0, 0, 2, 0, 1, 0}, make([]byte, 16)...),
		"каталог обрезан":  good[:10],
		"данные обрезаны":  good[:len(good)-5],
	}
	for name, data := range bad {
		if _, err := ICOImage(data, 16); err == nil && name != "данные обрезаны" {
			t.Errorf("%s: ждали ошибку", name)
		}
	}
	// Обрезанный хвост задевает последнюю (32) картинку.
	if _, err := ICOImage(good[:len(good)-5], 32); err == nil {
		t.Error("обрезанная картинка 32: ждали ошибку")
	}
}

// Ловит: значок любого тона не упаковывается или теряет размеры 16, 20, 24, 32.
func TestBuildICOAllTones(t *testing.T) {
	if len(IconSides) != 4 {
		t.Fatalf("стороны значка %v, ждали 16, 20, 24, 32", IconSides)
	}
	for _, tone := range allTones {
		ico, err := BuildICO("0", tone)
		if err != nil {
			t.Fatalf("%v: %v", tone, err)
		}
		for _, side := range []int{16, 20, 24, 32} {
			if _, err := ICOImage(ico, side); err != nil {
				t.Errorf("%v: %v", tone, err)
			}
		}
	}
}
