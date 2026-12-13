package guard

import (
	"fmt"
	"time"

	"pcblock/internal/systray"
)

// Экран «Перерыв на отдых» (8.2.3 п.12): картинка, заголовок, крупный таймер плитками табло
// остатка (общий код systray, D-53), «Можно снова в …», сообщение родителя. Решения о размерах и
// перерисовке здесь, окно Windows (lockscreen_windows.go) только кладёт пиксели и текст (PL-23).

const (
	restCatMinPx  = 64 // картинка меньше этого не показывается: на низком экране важнее кнопки
	restCatGapPx  = 12 // от картинки до заголовка
	restMarginPx  = 24 // поле столбца сверху и снизу (как FlowTop экрана блокировки)
	restTilesGap  = 8  // от заголовка до плиток (у плиток своё поле под тень)
	restUntilGap  = 4  // от плиток до «Можно снова в …»
	restMsgGap    = 12 // от «Можно снова» до сообщения родителя
	restMsgLineGp = 2  // между строками сообщения
)

// Экран перерыва в стиле «Игрового лобби» (FB-53, макет 0.8.8 — lock.py big_tiles, «Размеры» плана), при
// 96 dpi: заголовок 46 (обводка 4), плитки 74×94 (скругление 18, рамка 3, блик 4, тень 5), цифра 58
// (обводка 5), в паре через 8, подпись пары 15 (700) через 8, двоеточие 50 (обводка 4) и между парами и
// двоеточиями 12; «Можно снова в …» 22 (обводка 3); сообщение родителя — панель не шире 560, скругление 20,
// поля 12/18, значок 38 (глиф 21) через 12, текст 17 (700) не больше двух строк. Размеры плиток уплотнение
// уменьшает (FitLock: × 0,75, с открытой панелью × 0,6), подпись пары — нет.
const (
	restTitlePx        = 46
	restTileWPx        = 74
	restTileHPx        = 94
	restTileRadiusPx   = 18
	restTileHiPx       = 4
	restTileShadowPx   = 5
	restDigitPx        = 58
	restPairGapPx      = 8
	restTileLabelPx    = 15
	restTileLabelGapPx = 8
	restColonPx        = 50
	restColonMinPx     = 8 // двоеточие не уже этого, как ни мерь
	restItemGapPx      = 12
	restAgainPx        = 22
	restNoteMaxWPx     = 560
	restNoteRadiusPx   = 20
	restNotePadVPx     = 12
	restNotePadHPx     = 18
	restNoteBadgePx    = 38
	restNoteGlyphPx    = 21
	restNoteGapPx      = 12
	restNoteTextPx     = 17
)

// RestTiles — места плиток таймера при dpi: тот же расчёт, что у табло значка.
func RestTiles(dpi int) systray.CardLayout { return systray.NewTilesLayout(systray.CardScale(dpi)) }

// RestTimerView — табло для плиток таймера: цифры из RestView, спокойный цвет (перерыв — не
// конец времени).
func RestTimerView(r RestView) systray.CountdownView {
	return systray.CountdownView{Kind: systray.CountdownTime, Hours: r.Tiles[0], Minutes: r.Tiles[1], Seconds: r.Tiles[2], Status: systray.StatusNormal}
}

// RestCatSize — сторона картинки в пикселях: 160 px при 100 %. Если столбец экрана без картинки
// (columnH) вместе с ней не помещается в высоту areaH с полями, картинка уменьшается; меньше
// 64 px при 100 % — не показывается (0).
func RestCatSize(dpi int, areaH, columnH int32) int32 {
	free := areaH - 2*Scaled(restMarginPx, dpi) - columnH - Scaled(restCatGapPx, dpi)
	size := min(Scaled(RestCatPx, dpi), free)
	if size < Scaled(restCatMinPx, dpi) {
		return 0
	}
	return size
}

// OverBackground кладёт пиксели BGRA с предумноженной прозрачностью на сплошной фон (r, g, b):
// получаются непрозрачные пиксели для вывода на экран. Исходный срез не меняется.
func OverBackground(bgra []byte, r, g, b byte) []byte {
	out := make([]byte, len(bgra))
	for i := 0; i+3 < len(bgra); i += 4 {
		rest := 255 - uint32(bgra[i+3])
		out[i] = byte(uint32(bgra[i]) + uint32(b)*rest/255)
		out[i+1] = byte(uint32(bgra[i+1]) + uint32(g)*rest/255)
		out[i+2] = byte(uint32(bgra[i+2]) + uint32(r)*rest/255)
		out[i+3] = 255
	}
	return out
}

// RestTimerPixels — рисунок плиток таймера (без цифр) на фоне экрана: непрозрачные BGRA l.W×l.H.
func RestTimerPixels(l systray.CardLayout, r, g, b byte) []byte {
	img := systray.RenderTiles(l)
	bgra := make([]byte, len(img.Pix))
	for i := 0; i+3 < len(img.Pix); i += 4 {
		bgra[i], bgra[i+1], bgra[i+2], bgra[i+3] = img.Pix[i+2], img.Pix[i+1], img.Pix[i], img.Pix[i+3]
	}
	return OverBackground(bgra, r, g, b)
}

// LayoutKey — подпись вида экрана блокировки: окно перестраивается (раскладка, кнопки, фокус),
// только когда она меняется. Плашка — отдельное окно, секунды таймера перерыва перерисовывают
// только плитки (TimerChanged), поэтому в подпись они не входят.
func LayoutKey(v View, notice string) string {
	shown := v
	shown.Warning, shown.Rest, shown.Promo = nil, nil, nil
	key := fmt.Sprintf("%+v|%s", shown, notice)
	if r := v.Rest; r != nil {
		// Кадр стикера перерыва в подпись не входит (его выводит шаг кадров), сам стикер — входит (П5).
		key += fmt.Sprintf("|rest:%s|%s|%d|%d|%v", r.Message, r.Sticker, r.Started.UnixMilli(), r.Frames, r.Still)
	}
	if p := v.Promo; p != nil {
		// Кадр стикера в подпись не входит: его перерисовывает только прямоугольник стикера.
		key += fmt.Sprintf("|promo:%s|%s|%v|%d|%d|%v", p.Sticker, p.Text, p.OK, p.Started.UnixMilli(), p.Frames, p.Still)
	}
	return key
}

// TimerChanged: у экрана перерыва сменились цифры таймера.
func TimerChanged(old, now View) bool {
	return old.Rest != nil && now.Rest != nil && old.Rest.Tiles != now.Rest.Tiles
}

// StickerAnimating: стикер ответа на промокод показан и движется (по кругу, пока ответ на экране) —
// окну нужен шаг кадров. Анимации Windows выключены или кадр один — шаг не нужен.
func StickerAnimating(v View) bool {
	return v.Promo != nil && !v.Promo.Still && v.Promo.Frames > 1
}

// RestAnimating: стикер перерыва на экране и движется — окну нужен шаг кадров (8.2.3 п. 12, R-3).
// Анимации Windows выключены или кадр один — шаг не нужен (PL-89).
func RestAnimating(v View) bool {
	return v.Rest != nil && !v.Rest.Still && v.Rest.Frames > 1
}

// RestStickerFrame — кадр стикера перерыва r в момент now (по кругу от начала перерыва).
func RestStickerFrame(r *RestView, now time.Time) int {
	if r == nil {
		return 0
	}
	return stickerFrameAt(r.Started, now, r.Frames, r.Still)
}

// timerText — таймер перерыва словами для отчёта стража: «00:14:59».
func timerText(r *RestView) string {
	if r == nil {
		return ""
	}
	return r.Tiles[0] + ":" + r.Tiles[1] + ":" + r.Tiles[2]
}
