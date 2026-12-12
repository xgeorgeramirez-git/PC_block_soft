package guard

import "math"

// Рисунок блоков новых видов «Игрового лобби» (lobby.go) тем же способом, что плашка про программы
// (plaquerender.go): кнопки плашки 1 мин двух тонов, плитки табло, значок раздела с белым глифом. Глифы
// — фигуры по расстоянию до контура в поле 24×24 (kit.py G: «game», «video», «moon»).

// lobbyTone — цвета объёмной кнопки (kit.py BTN): верх градиента, с 55 % высоты, нижняя полоса и они же
// под мышью.
type lobbyTone struct{ top, mid, low, hotTop, hotMid uint32 }

var lobbyTones = [2]lobbyTone{
	lobbyGold:  {plaqueBtnTop, plaqueBtnMid, plaqueBtnLow, plaqueBtnHotTop, plaqueBtnHotMid},
	lobbyGreen: {0x7CF29B, 0x2FCB5C, 0x1C9440, 0xA8F7BE, 0x5AD97E},
}

// lobbyButton рисует объёмную кнопку b тона tone: тень, рамка, градиент, нижняя полоса, белый блик;
// hot — светлее.
func lobbyButton(buf []byte, l PlaqueLayout, b Rect, tone int, hot bool) {
	w, h := l.W, l.H
	t := lobbyTones[lobbyGold]
	if tone >= 0 && tone < len(lobbyTones) {
		t = lobbyTones[tone]
	}
	noteFillRound(buf, w, h, plaqueShift(b, l.BtnShadow), l.BtnRadius, PlaqueInkRGB)
	noteFillRound(buf, w, h, b, l.BtnRadius, PlaqueInkRGB)
	bi := plaqueInset(b, l.Border)
	rad := max(0, l.BtnRadius-l.Border)
	top, mid := t.top, t.mid
	if hot {
		top, mid = t.hotTop, t.hotMid
	}
	cover := func(x, y float64) float64 { return noteCover(noteSDF(x, y, bi, float64(rad))) }
	span := math.Max(1, 0.55*float64(bi.Bottom-bi.Top))
	for y := bi.Top - 1; y <= bi.Bottom; y++ {
		c := plaqueLerp(top, mid, (float64(y-bi.Top)+0.5)/span)
		notePaint(buf, w, h, Rect{Left: bi.Left - 1, Top: y, Right: bi.Right + 1, Bottom: y + 1}, c, 1, cover)
	}
	plaqueInsetBand(buf, w, h, bi, rad, -l.BtnStrip, t.low, 1)
	plaqueInsetBand(buf, w, h, bi, rad, l.Hi, 0xFFFFFF, 0.55)
}

// lobbyTiles рисует плитки табло: рамка #0B1D5C, фон #0A1A55, блик сверху #2D4DC0.
func lobbyTiles(buf []byte, l PlaqueLayout) {
	for _, t := range l.Tiles {
		if t == (Rect{}) {
			continue
		}
		noteFillRound(buf, l.W, l.H, t, l.TileRadius, PlaqueInkRGB)
		in := plaqueInset(t, l.Border)
		rad := max(0, l.TileRadius-l.Border)
		noteFillRound(buf, l.W, l.H, in, rad, LobbyTileRGB)
		plaqueInsetBand(buf, l.W, l.H, in, rad, l.Hi, LobbyTileHi, 1)
	}
}

// lobbyBadge рисует значок раздела tag в l.Tag (kit.py badge): рамка, цвет раздела, тень снизу и блик
// сверху, белый глиф 17/30 стороны по центру. Неизвестный tag или нет места — ничего.
func lobbyBadge(buf []byte, l PlaqueLayout, tag string) {
	_, rgb, ok := lobbyTag(tag)
	r := l.Tag
	if !ok || r == (Rect{}) {
		return
	}
	noteFillRound(buf, l.W, l.H, r, l.TagRadius, PlaqueInkRGB)
	in := plaqueInset(r, l.Border)
	rad := max(0, l.TagRadius-l.Border)
	noteFillRound(buf, l.W, l.H, in, rad, rgb)
	side := float64(r.Right - r.Left)
	plaqueInsetBand(buf, l.W, l.H, in, rad, -int32(math.Round(side*4/30)), 0x000000, 0.2)
	plaqueInsetBand(buf, l.W, l.H, in, rad, l.Hi, 0xFFFFFF, 0.4)
	g := side * 17 / 30
	ox := float64(r.Left+r.Right)/2 - g/2
	oy := float64(r.Top+r.Bottom)/2 - g/2
	sc := g / 24
	box := Rect{Left: int32(ox) - 1, Top: int32(oy) - 1, Right: int32(ox+g) + 2, Bottom: int32(oy+g) + 2}
	notePaint(buf, l.W, l.H, box, 0xFFFFFF, 1, func(x, y float64) float64 {
		return noteCover(lobbyGlyphSDF(tag, (x-ox)/sc, (y-oy)/sc) * sc)
	})
}

// sdRoundF — расстояние до скруглённого прямоугольника (x0, y0)–(x1, y1) радиуса r; меньше нуля внутри.
func sdRoundF(px, py, x0, y0, x1, y1, r float64) float64 {
	cx, cy := (x0+x1)/2, (y0+y1)/2
	hx, hy := (x1-x0)/2-r, (y1-y0)/2-r
	qx, qy := math.Abs(px-cx)-hx, math.Abs(py-cy)-hy
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

// sdCircle — расстояние до круга с центром (cx, cy) радиуса r.
func sdCircle(px, py, cx, cy, r float64) float64 { return math.Hypot(px-cx, py-cy) - r }

// sdTri — расстояние до треугольника a, b, c (обход по часовой стрелке в экранных координатах) как
// наибольшее из расстояний до полуплоскостей сторон: внутри и у краёв верно, для сглаживания хватает.
func sdTri(px, py float64, pts [3][2]float64) float64 {
	d := math.Inf(-1)
	for i := 0; i < 3; i++ {
		a, b := pts[i], pts[(i+1)%3]
		ex, ey := b[0]-a[0], b[1]-a[1]
		n := math.Hypot(ex, ey)
		// Наружная нормаль стороны при обходе по часовой стрелке (ось y вниз): (ey, -ex).
		d = math.Max(d, ((px-a[0])*ey-(py-a[1])*ex)/n)
	}
	return d
}

// lobbyGlyphSDF — расстояние до глифа tag в поле 24×24 (kit.py G); неизвестный — пусто (+∞).
func lobbyGlyphSDF(tag string, u, v float64) float64 {
	switch tag {
	case TagGame:
		// Геймпад: капсула 2…22 × 7…17, вырезы — крестик и две кнопки.
		body := sdRoundF(u, v, 2, 7, 22, 17, 5)
		plus := math.Min(sdRoundF(u, v, 6.5, 10.2, 8.1, 14.4, 0), sdRoundF(u, v, 5.2, 11.5, 9.4, 13.1, 0))
		dots := math.Min(sdCircle(u, v, 16, 11.6, 1.1), sdCircle(u, v, 18.2, 13.9, 1.1))
		return math.Max(body, -math.Min(plus, dots))
	case TagVideo:
		// Экран 2…22 × 5…19 со скруглением 3, вырез — треугольник «играть».
		body := sdRoundF(u, v, 2, 5, 22, 19, 3)
		play := sdTri(u, v, [3][2]float64{{10, 9}, {15, 12}, {10, 15}})
		return math.Max(body, -play)
	case TagNight:
		// Месяц: круг радиуса 8,5 без круга радиуса 7,85 через те же концы дуги.
		return math.Max(sdCircle(u, v, 12.65, 11.35, 8.5), -sdCircle(u, v, 14.95, 9.05, 7.85))
	}
	return math.Inf(1)
}
