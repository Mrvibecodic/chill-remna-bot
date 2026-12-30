package app

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Каждое действие, которое попадает в журнал администратора, подписано в
// веб-админке словами, и подписей для несуществующих действий нет.
func TestAdminAuditLabelsComplete(t *testing.T) {
	read := func(name string) string {
		raw, err := os.ReadFile("../web/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	_, table, _ := strings.Cut(read("admin_static/audit_labels.js"), "const AUDIT_ACTIONS = [")
	table, _, _ = strings.Cut(table, "\n];")
	labels := map[string]bool{}
	for _, entry := range regexp.MustCompile(`(?m)^  \['[^']+', '[^']+', ((?:'[^']+'(?: \+\n *)?)+)\]`).FindAllStringSubmatch(table, -1) {
		for _, part := range regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(entry[1], -1) {
			for _, key := range strings.Fields(part[1]) {
				if labels[key] {
					t.Errorf("действие %q подписано дважды", key)
				}
				labels[key] = true
			}
		}
	}
	// Итоги фоновых операций и виды ввода, которых нет в списках ниже.
	actions := []string{"rsimp:result", "wh:apply_result", "wh:port_result", "bk:send_result", "bk:destination_result", "bk:restore_result",
		"reconfigure:result", "bc:result", "addsub:sync_result", "input:text", "input:welcome", "input:emoji", "input:logo", "input:banner",
		"input:torrent_unblock_text", "input:p2p_reject", "input:blocklist"}
	for action := range telegramAuditedActions {
		actions = append(actions, action)
	}
	for input := range telegramAuditedInputs {
		actions = append(actions, "input:"+input)
	}
	for _, route := range regexp.MustCompile(`"POST /api/admin/([^"]+)"`).FindAllStringSubmatch(read("server.go"), -1) {
		if !strings.HasPrefix(route[1], "auth/") {
			actions = append(actions, route[1])
		}
	}
	for _, action := range actions {
		if !labels[action] {
			t.Errorf("действие %q без подписи в audit_labels.js", action)
		}
		delete(labels, action)
	}
	for key := range labels {
		t.Errorf("подпись для несуществующего действия %q", key)
	}
}
