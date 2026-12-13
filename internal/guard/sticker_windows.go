//go:build windows

package guard

import (
	"sync/atomic"
	"time"
	"unsafe"
)

// Шаг кадров стикеров стража (ответ на промокод и стикер перерыва на экране блокировки — lockscreen_windows.go;
// плашки «Игрового лобби» и «Сообщение от родителя» — свои окна): горутина с time.Ticker, а не WM_TIMER (тот
// кратен шагу системных часов 15,6 мс), будит поток окон сообщением; кадр поток окон выбирает по часам.

var (
	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procBitBlt                 = gdi32.NewProc("BitBlt")
)

const (
	srcCopy = 0x00CC0020

	spiGetClientAreaAnimation = 0x1042

	// animStep — шаг проверки кадра: вдвое чаще кадров (60 раз в секунду при 30 кадрах/с), так кадр
	// меняется через раз и стоит на экране ровно свои 33 мс.
	animStep = time.Second / (2 * StickerFPS)

	// wmAppStickerReady — спрайт стикера экрана блокировки разобран в своей горутине (lockUI.spriteReady).
	wmAppStickerReady = wmApp + 11
	// wmAppStickerFrame — шаг кадров стикера (скрытому окну стража): вывести кадр, если он сменился.
	wmAppStickerFrame = wmApp + 12
)

// clientAreaAnimation — включены ли анимации Windows («Эффекты анимации» в параметрах);
// не удалось прочитать — включены.
func clientAreaAnimation() bool {
	var on int32 = 1
	r, _, _ := procSystemParametersInfo.Call(spiGetClientAreaAnimation, 0, uintptr(unsafe.Pointer(&on)), 0)
	if r == 0 {
		return true
	}
	return on != 0
}

// stickerAnim — шаг кадров: горутина раз в animStep шлёт окну hwnd сообщение wmAppStickerFrame. Пока
// прошлое сообщение не разобрано (поток окон занят), новое не шлётся: очередь не копится, а кадр
// поток окон выбирает по часам, так что пропущенный шаг движение не замедляет.
type stickerAnim struct {
	stop   chan struct{}
	posted atomic.Bool // сообщение в пути
}

func startStickerAnim(hwnd uintptr) *stickerAnim {
	s := &stickerAnim{stop: make(chan struct{})}
	go safely(func() {
		t := time.NewTicker(animStep)
		defer t.Stop()
		for {
			select {
			case <-s.stop:
				return
			case <-t.C:
				if s.posted.CompareAndSwap(false, true) {
					if r, _, _ := procPostMessage.Call(hwnd, wmAppStickerFrame, 0, 0); r == 0 {
						s.posted.Store(false)
					}
				}
			}
		}
	})
	return s
}

// handled: поток окон разобрал сообщение шага.
func (s *stickerAnim) handled() { s.posted.Store(false) }

func (s *stickerAnim) close() { close(s.stop) }
