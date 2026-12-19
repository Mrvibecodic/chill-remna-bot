package storage

import (
	"context"
	"testing"

	"remnabot/internal/model"
)

func TestUserContactsAndListedAccess(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		for _, id := range []int64{7201, 7202, -7203} {
			if err := st.UpsertUser(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		if err := st.CreateWebUser(ctx, &model.WebUser{TgID: -7203, Email: "client7203@example.com", PassHash: "x"}); err != nil {
			t.Fatal(err)
		}
		if err := st.SetWhitelisted(ctx, 7201, true); err != nil {
			t.Fatal(err)
		}
		if err := st.SetWebApproved(ctx, -7203, true); err != nil {
			t.Fatal(err)
		}
		// Номеров больше, чем влезает в один запрос.
		ids := []int64{7201, 7202, -7203, 7299}
		for i := range int64(userContactsBatch) {
			ids = append(ids, 800000+i)
		}
		contacts, err := st.UserContacts(ctx, ids)
		if err != nil || len(contacts) != 3 || contacts[-7203].Email != "client7203@example.com" || contacts[7201].Email != "" {
			t.Fatalf("contacts: %v, %v", contacts, err)
		}
		if empty, err := st.UserContacts(ctx, nil); err != nil || len(empty) != 0 {
			t.Fatalf("no ids: %v, %v", empty, err)
		}
		for name, list := range map[string]func() ([]model.User, int, error){
			"список": func() ([]model.User, int, error) { return st.ListUsers(ctx, 100, 0) },
			"поиск":  func() ([]model.User, int, error) { return st.SearchUsers(ctx, "720", 100, 0) },
		} {
			users, _, err := list()
			if err != nil {
				t.Fatal(err)
			}
			got := map[int64]model.User{}
			for _, u := range users {
				got[u.TelegramID] = u
			}
			if !got[7201].Whitelisted || got[7202].Whitelisted || !got[-7203].WebApproved || got[7201].WebApproved {
				t.Fatalf("%s: доступ не прочитан: %+v", name, got)
			}
		}
		if err := st.RecordAccessRequest(ctx, model.AdminAccessRequestP2P, -7203); err != nil {
			t.Fatal(err)
		}
		items, _, err := st.ListAccessRequests(ctx, model.AdminAccessRequestP2P, 20, 0)
		if err != nil || len(items) != 1 || items[0].Email != "client7203@example.com" {
			t.Fatalf("заявка без почты: %+v, %v", items, err)
		}
	})
}

func TestSwapBalance(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		if err := st.AddBalance(ctx, 7301, 500); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			id, expected, next int64
			ok                 bool
			balance            int64
		}{
			{7301, 400, 900, false, 500}, // баланс уже другой
			{7301, 500, 900, true, 900},
			{7301, 500, 900, false, 900}, // повтор того же запроса
			{7399, 0, 100, false, 0},     // пользователя нет
		} {
			ok, err := st.SwapBalance(ctx, tc.id, tc.expected, tc.next)
			if err != nil || ok != tc.ok {
				t.Fatalf("%+v: ok=%v err=%v", tc, ok, err)
			}
			u, err := st.GetUser(ctx, tc.id)
			if err != nil || (u == nil) != (tc.balance == 0) || (u != nil && u.Balance != tc.balance) {
				t.Fatalf("%+v: %+v, %v", tc, u, err)
			}
		}
		if _, err := st.SwapBalance(ctx, 7301, 900, -1); err == nil {
			t.Fatal("отрицательный баланс принят")
		}
	})
}
