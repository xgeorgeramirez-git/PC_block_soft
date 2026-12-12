package ipc

import "testing"

// Ловит: путь строки группы разбирается неоднозначно («group:07», «group:-1», «group:», путь
// программы с «group:» внутри) — команда задела бы чужую группу или программу.
func TestGroupOfPath(t *testing.T) {
	if p := GroupPath(7); p != "group:7" {
		t.Fatalf("GroupPath(7) = %q", p)
	}
	if id, ok := GroupOfPath("group:7"); !ok || id != 7 {
		t.Errorf("group:7 = %d, %v", id, ok)
	}
	for _, p := range []string{"group:", "group:07", "group:-1", "group:0", "group:1x", `c:\group:1.exe`, "Group:1", ""} {
		if id, ok := GroupOfPath(p); ok {
			t.Errorf("GroupOfPath(%q) = %d, true; want не группа", p, id)
		}
	}
}
