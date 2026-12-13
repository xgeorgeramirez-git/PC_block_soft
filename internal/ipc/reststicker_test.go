package ipc

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Стикеры экрана перерыва (D-134, ТЗ 8.2.3 п.12): набор по кругу и поля статуса и состояния стража.

// Ловит: набор не тот или не в том порядке (очередь макета 0.8.8: 112, 041, 054, 046, 078, 019, 080).
func TestRestStickersSet(t *testing.T) {
	want := []string{"112", "041", "054", "046", "078", "019", "080"}
	if !slices.Equal(RestStickers[:], want) {
		t.Fatalf("RestStickers %v, want %v", RestStickers, want)
	}
}

// Ловит: поле restSticker уходит в JSON у статуса без перерыва (omitempty) или теряется у перерыва;
// lockSticker стража — так же.
func TestRestStickerJSON(t *testing.T) {
	b, err := json.Marshal(ChildStatus{Name: "Миша", Lock: LockTimeUp})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "restSticker") {
		t.Fatalf("restSticker у экрана без перерыва: %s", b)
	}
	b, _ = json.Marshal(ChildStatus{Name: "Миша", Lock: LockRest, RestSticker: "046"})
	if !strings.Contains(string(b), `"restSticker":"046"`) {
		t.Fatalf("нет restSticker у перерыва: %s", b)
	}
	var back ChildStatus
	if err := json.Unmarshal(b, &back); err != nil || back.RestSticker != "046" {
		t.Fatalf("обратно: %q, %v", back.RestSticker, err)
	}
	b, _ = json.Marshal(GuardStateReply{})
	if strings.Contains(string(b), "lockSticker") {
		t.Fatalf("lockSticker без экрана: %s", b)
	}
	b, _ = json.Marshal(GuardStateReply{LockSticker: "112"})
	if !strings.Contains(string(b), `"lockSticker":"112"`) {
		t.Fatalf("нет lockSticker: %s", b)
	}
}
