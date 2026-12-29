package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// heldMsg — ждущее сообщение или действие (протокол 1.7, раздел 3): живёт до HoldUntilMs, выдаётся
// опросом, пока компьютер не ответит; выданное и неотвеченное — снова не раньше чем через heldRegive.
type heldMsg struct {
	Msg         Msg    `json:"msg"`
	PCID        string `json:"pcId"`
	HoldUntilMs int64  `json:"holdUntilMs"`
	AcceptedMs  int64  `json:"acceptedMs"`
	// Handed — хоть раз выдано опросом. В файле: после перезапуска сервера отмена выданного всё так же
	// отвечает handed (компьютер мог его уже выполнить), а не удаляет его.
	Handed  bool  `json:"handed,omitempty"`
	givenMs int64 // в памяти: когда выдано опросом (0 — не выдавалось с запуска сервера)
}

const (
	// heldMaxPerPC — ждущих сообщений и действий вместе на компьютер (больше — 503 busy).
	heldMaxPerPC = 50
	heldMaxAhead = 26 * time.Hour
	// heldRegive — выданное и неотвеченное выдаётся снова (FB-57): ответ компьютера занимает секунды, повтор
	// безвреден (компьютер отсекает его по id), а потерянная с оборвавшимся соединением команда не ждёт минуту.
	heldRegive = 15 * time.Second
	heldFile   = "held.json"
)

type heldData struct {
	V    int       `json:"v"`
	Held []heldMsg `json:"held"`
}

// saveHeld пишет весь список ждущих атомарно (как relay.json). Без отступов и без экранирования
// < > &: тело сообщения в файле — те же байты, что уйдут опросом (MarshalIndent переформатировал
// бы его).
func (st *Store) saveHeld(list []heldMsg) error {
	if list == nil {
		list = []heldMsg{}
	}
	raw, err := encodeJSON(heldData{V: 1, Held: list})
	if err != nil {
		return err
	}
	return writeAtomic(st.dir, heldFile, raw)
}

// loadHeld читает held.json: нет файла — пусто; испорченный — ошибка (сервер не запускается,
// ждущие сообщения не теряются молча).
func (st *Store) loadHeld() ([]heldMsg, error) {
	raw, err := os.ReadFile(filepath.Join(st.dir, heldFile))
	if errors.Is(err, os.ErrNotExist) {
		return []heldMsg{}, nil
	}
	if err != nil {
		return nil, err
	}
	var d heldData
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("%s испорчен: %w", heldFile, err)
	}
	if d.Held == nil {
		d.Held = []heldMsg{}
	}
	return d.Held, nil
}

// ---------- ждущие на сервере (всё под s.mu) ----------

// phoneOf — телефон phoneID привязан к компьютеру pcID.
func (s *Server) phoneOf(pcID, phoneID string) bool {
	for _, ph := range s.store.data.Phones {
		if ph.ID == phoneID && ph.PCID == pcID {
			return true
		}
	}
	return false
}

// heldKeep — ждущее сообщение ещё живо: срок не прошёл, компьютер и телефон на месте.
func (s *Server) heldKeep(h heldMsg, nowMs int64) bool {
	return h.HoldUntilMs > nowMs && s.pcExists(h.PCID) && s.phoneOf(h.PCID, h.Msg.From)
}

// loadHeldInto раскладывает ждущие из файла по компьютерам; лишнее (истёкшее, чужой компьютер,
// отвязанный телефон) отбрасывает и, если было что отбросить, переписывает файл.
func (s *Server) loadHeldInto(list []heldMsg, now time.Time) {
	sort.SliceStable(list, func(i, j int) bool { return list[i].AcceptedMs < list[j].AcceptedMs })
	dropped := 0
	for _, h := range list {
		if !s.heldKeep(h, now.UnixMilli()) {
			dropped++
			continue
		}
		h.givenMs = 0
		b := s.box(h.PCID)
		b.held = append(b.held, h)
	}
	if dropped > 0 {
		s.cfg.Log.Printf("ждущих сообщений отброшено при запуске: %d", dropped)
		s.persistHeld()
	}
}

// dropHeld убирает ждущие, которые больше не нужны (у одного компьютера или у всех при pcID == "").
// true — список изменился.
func (s *Server) dropHeld(pcID string, now time.Time) bool {
	changed := false
	for id, b := range s.boxes {
		if pcID != "" && id != pcID {
			continue
		}
		kept := b.held[:0]
		for _, h := range b.held {
			if s.heldKeep(h, now.UnixMilli()) {
				kept = append(kept, h)
			}
		}
		if len(kept) != len(b.held) {
			changed = true
			for i := len(kept); i < len(b.held); i++ {
				b.held[i] = heldMsg{}
			}
			b.held = kept
		}
	}
	return changed
}

// heldList — все ждущие сервера по времени приёма (для файла). Совпавший момент приёма не
// переставляет ждущие одного компьютера: внутри компьютера — порядок его списка (порядок отправки,
// R-10), компьютеры — по pcId (файл не меняется от порядка обхода карты).
func (s *Server) heldList() []heldMsg {
	ids := make([]string, 0, len(s.boxes))
	for id := range s.boxes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := []heldMsg{}
	for _, id := range ids {
		out = append(out, s.boxes[id].held...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].AcceptedMs < out[j].AcceptedMs })
	return out
}

// persistHeld переписывает held.json; сбой — только журнал (для путей, где сообщение уже не ждёт).
func (s *Server) persistHeld() {
	if err := s.store.saveHeld(s.heldList()); err != nil {
		s.cfg.Log.Printf("запись %s: %v", heldFile, err)
	}
}

// takeHeld выдаёт ждущие компьютера для опроса: живые, не выданные за последние heldRegive,
// по времени приёма, в пределах budget (первое — всегда). Отмечает выдачу. used — байтов занято;
// handed — хоть одно выдано впервые (отметку Handed надо записать в held.json).
func (b *pcBox) takeHeld(now time.Time, budget int) (out []Msg, used int, handed bool) {
	out = []Msg{}
	nowMs := now.UnixMilli()
	for i := range b.held {
		h := &b.held[i]
		if h.HoldUntilMs <= nowMs || (h.givenMs != 0 && nowMs-h.givenMs < heldRegive.Milliseconds()) {
			continue
		}
		sz := msgSize(h.Msg)
		if len(out) > 0 && used+sz > budget {
			break
		}
		used += sz
		out = append(out, h.Msg)
		h.givenMs = nowMs
		if !h.Handed {
			h.Handed, handed = true, true
		}
	}
	return out, used, handed
}

// cancelHeld — отмена ждущего id телефоном from (протокол 1.7, раздел 3): невыданное убирается
// (canceled), выданное остаётся (handed — компьютер мог его выполнить), чужое и неизвестное — ни то,
// ни другое.
func (b *pcBox) cancelHeld(id, from string) (canceled, handed bool) {
	for _, h := range b.held {
		if h.Msg.ID != id || h.Msg.From != from {
			continue
		}
		if h.Handed {
			return false, true
		}
		return b.removeHeld(id, from), false
	}
	return false, false
}

// heldRetry — ждущее телефона from того же вида kind с теми же байтами data, что в body, ещё
// живое (протокол 1.7, раздел 3): телефон повторяет неотвеченное после обрыва связи теми же
// байтами data, подпись при этом другая (ECDSA случайна). Сравниваются только сырые байты data,
// подписанные поля не разбираются (PL-85). Нет data (телефон до 0.8.7, тело не объект) — не повтор.
func (b *pcBox) heldRetry(from, kind string, body json.RawMessage, now time.Time) (id string, ok bool) {
	data := signedData(body)
	if data == nil {
		return "", false
	}
	nowMs := now.UnixMilli()
	for _, h := range b.held {
		if h.Msg.From == from && h.Msg.Kind == kind && h.HoldUntilMs > nowMs &&
			bytes.Equal(signedData(h.Msg.Body), data) {
			return h.Msg.ID, true
		}
	}
	return "", false
}

// signedData — сырые байты поля data подписанного блока; nil — поля нет, null или тело не объект.
func signedData(body json.RawMessage) []byte {
	var sb struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &sb) != nil || len(sb.Data) == 0 || bytes.Equal(sb.Data, []byte("null")) {
		return nil
	}
	return sb.Data
}

// removeHeld убирает ждущее id, отправленное телефоном from; true — было.
func (b *pcBox) removeHeld(id, from string) bool {
	for i, h := range b.held {
		if h.Msg.ID == id && h.Msg.From == from {
			copy(b.held[i:], b.held[i+1:])
			b.held[len(b.held)-1] = heldMsg{}
			b.held = b.held[:len(b.held)-1]
			return true
		}
	}
	return false
}

// heldLen — для тестов.
func (s *Server) heldLen(pcID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b := s.boxes[pcID]; b != nil {
		return len(b.held)
	}
	return 0
}
