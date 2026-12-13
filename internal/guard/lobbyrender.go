package guard

import "math"

// Рисунок блоков новых видов «Игрового лобби» (lobby.go) тем же способом, что плашка про программы
// (plaquerender.go): кнопки плашки 1 мин двух тонов, плитки табло, значок раздела с белым глифом. Глифы
// — фигуры по расстоянию до контура в поле 24×24 (kit.py G: «game», «video», «moon»; для экрана блокировки
// 0.8.8 — «chart», «home», «msg», «shield» и монета COIN).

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
	case GlyphChart:
		// График: три столбика 4…8 × 10…20, 10…14 × 4…20, 16…20 × 13…20.
		return math.Min(sdRoundF(u, v, 4, 10, 8, 20, 0), math.Min(sdRoundF(u, v, 10, 4, 14, 20, 0), sdRoundF(u, v, 16, 13, 20, 20, 0)))
	case GlyphHome:
		return sdPoly(u, v, glyphHome)
	case GlyphMsg:
		// Облачко: 2…22 × 4…18 со скруглением 2 и хвостик вниз-влево до (4, 22).
		return math.Min(sdRoundF(u, v, 2, 4, 22, 18, 2), sdPoly(u, v, glyphMsgTail))
	case GlyphShield:
		return sdPoly(u, v, glyphShield)
	}
	return math.Inf(1)
}

// Контуры глифов kit.py G в поле 24×24: домик с дверью (путь целиком) и хвостик сообщения (заходит в
// облачко, чтобы на стыке не было шва).
var (
	glyphHome = [][2]float64{{12, 3}, {2, 11.5}, {5, 11.5}, {5, 21}, {10.5, 21}, {10.5, 15}, {13.5, 15}, {13.5, 21},
		{19, 21}, {19, 11.5}, {22, 11.5}}
	glyphMsgTail = [][2]float64{{4, 16}, {9, 16}, {9, 18}, {4, 22}}
	glyphShield  = shieldPolygon()
)

// shieldPolygon — щит kit.py: «M12 2 4 5v6c0 5 3.4 9.4 8 11 4.6-1.6 8-6 8-11V5z», кривые — по 12 точек.
func shieldPolygon() [][2]float64 {
	pts := [][2]float64{{12, 2}, {4, 5}, {4, 11}}
	bez := func(p0, p1, p2, p3 [2]float64) {
		for i := 1; i <= 12; i++ {
			t := float64(i) / 12
			a, b, c, d := (1-t)*(1-t)*(1-t), 3*(1-t)*(1-t)*t, 3*(1-t)*t*t, t*t*t
			pts = append(pts, [2]float64{a*p0[0] + b*p1[0] + c*p2[0] + d*p3[0], a*p0[1] + b*p1[1] + c*p2[1] + d*p3[1]})
		}
	}
	bez([2]float64{4, 11}, [2]float64{4, 16}, [2]float64{7.4, 20.4}, [2]float64{12, 22})
	bez([2]float64{12, 22}, [2]float64{16.6, 20.4}, [2]float64{20, 16}, [2]float64{20, 11})
	return append(pts, [2]float64{20, 5})
}

// sdPoly — расстояние до многоугольника pts (замкнут, любой обход); меньше нуля внутри.
func sdPoly(px, py float64, pts [][2]float64) float64 {
	d := (px-pts[0][0])*(px-pts[0][0]) + (py-pts[0][1])*(py-pts[0][1])
	s := 1.0
	for i, j := 0, len(pts)-1; i < len(pts); j, i = i, i+1 {
		ex, ey := pts[j][0]-pts[i][0], pts[j][1]-pts[i][1]
		wx, wy := px-pts[i][0], py-pts[i][1]
		k := math.Max(0, math.Min(1, (wx*ex+wy*ey)/(ex*ex+ey*ey)))
		bx, by := wx-ex*k, wy-ey*k
		d = math.Min(d, bx*bx+by*by)
		c1, c2, c3 := py >= pts[i][1], py < pts[j][1], ex*wy > ey*wx
		if (c1 && c2 && c3) || (!c1 && !c2 && !c3) {
			s = -s
		}
	}
	return s * math.Sqrt(d)
}

// lobbyCoin рисует монету kit.py COIN (поле 40×40) в квадрат r буфера w×h: нижний круг #C97B00 и верхний
// #FFC53A с обводкой INK 3, кольцо #E79A00 2,5 и стрелка #A85E00 3 с круглыми концами. Координаты поля
// считаются от центра r (разность целых и половин точна): тот же рисунок при любом сдвиге буфера.
func lobbyCoin(buf []byte, w, h int32, r Rect) {
	side := float64(min(r.Right-r.Left, r.Bottom-r.Top))
	if side <= 0 {
		return
	}
	sc := side / 40
	lcx, lcy := float64(r.Left+r.Right)/2, float64(r.Top+r.Bottom)/2
	field := func(x, y float64) (float64, float64) { return (x-lcx)/sc + 20, (y-lcy)/sc + 20 }
	box := Rect{Left: r.Left - 1, Top: r.Top - 1, Right: r.Right + 1, Bottom: r.Bottom + 1}
	layer := func(c uint32, sdf func(u, v float64) float64) {
		notePaint(buf, w, h, box, c, 1, func(x, y float64) float64 {
			u, v := field(x, y)
			return noteCover(sdf(u, v) * sc)
		})
	}
	disk := func(cy, rad float64) func(u, v float64) float64 {
		return func(u, v float64) float64 { return sdCircle(u, v, 20, cy, rad) }
	}
	layer(PlaqueInkRGB, disk(21.5, 17.5))
	layer(0xC97B00, disk(21.5, 14.5))
	layer(PlaqueInkRGB, disk(19, 17.5))
	layer(0xFFC53A, disk(19, 14.5))
	layer(0xE79A00, func(u, v float64) float64 { return math.Abs(sdCircle(u, v, 20, 19, 10.5)) - 1.25 })
	layer(0xA85E00, func(u, v float64) float64 {
		return math.Min(plaqueSegDist(u, v, 20, 13, 20, 19.2), plaqueSegDist(u, v, 20, 19.2, 23.6, 21.4)) - 1.5
	})
}
