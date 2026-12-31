package remnawave

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
)

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Node — нода панели.
type Node struct {
	UUID        string
	Name        string
	CountryCode string
	Address     string
	// IPs — известные панели адреса ноды (новые панели).
	IPs       []string
	Disabled  bool
	Connected bool
	// Inbounds — инбаунды, включённые на ноде.
	Inbounds []NodeInbound
}

// NodeInbound — инбаунд профиля, включённый на ноде.
type NodeInbound struct {
	UUID string
	Tag  string
}

// ListNodes — ноды панели.
func (c *Client) ListNodes(ctx context.Context) ([]Node, error) {
	resp, err := c.do(ctx, http.MethodGet, "/api/nodes", nil)
	if err != nil {
		return nil, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, classifyHTTP(resp)
	}
	var env struct {
		Response []struct {
			UUID        string `json:"uuid"`
			Name        string `json:"name"`
			CountryCode string `json:"countryCode"`
			Address     string `json:"address"`
			IPs         []struct {
				IP string `json:"ip"`
			} `json:"ips"`
			IsDisabled  bool `json:"isDisabled"`
			IsConnected bool `json:"isConnected"`
			Profile     struct {
				Inbounds []struct {
					UUID string `json:"uuid"`
					Tag  string `json:"tag"`
				} `json:"activeInbounds"`
			} `json:"configProfile"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, fmt.Errorf("разбор ответа панели: %w", err)
	}
	out := make([]Node, 0, len(env.Response))
	for _, n := range env.Response {
		node := Node{UUID: n.UUID, Name: n.Name, CountryCode: n.CountryCode, Address: n.Address, Disabled: n.IsDisabled, Connected: n.IsConnected}
		for _, ip := range n.IPs {
			node.IPs = append(node.IPs, ip.IP)
		}
		for _, ib := range n.Profile.Inbounds {
			node.Inbounds = append(node.Inbounds, NodeInbound{UUID: ib.UUID, Tag: ib.Tag})
		}
		out = append(out, node)
	}
	return out, nil
}

// SubRequest — одно обращение клиента за подпиской.
type SubRequest struct {
	At        string
	UserAgent string
}

// SubscriptionRequests — последние обращения клиентов за подпиской
// пользователя, новые сверху. Маршрут есть у панелей 3.x; у остальных —
// ошибка, и карточка просто не показывает блок.
func (c *Client) SubscriptionRequests(ctx context.Context, ref UserRef) ([]SubRequest, error) {
	if ref.Empty() {
		return nil, fmt.Errorf("пустая ссылка на пользователя")
	}
	resp, err := c.do(ctx, http.MethodGet, "/api/users/"+ref.path()+"/subscription-request-history", nil)
	if err != nil {
		return nil, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, classifyHTTP(resp)
	}
	var env struct {
		Response struct {
			Records []struct {
				RequestAt string  `json:"requestAt"`
				UserAgent *string `json:"userAgent"`
			} `json:"records"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, fmt.Errorf("разбор ответа панели: %w", err)
	}
	out := make([]SubRequest, 0, len(env.Response.Records))
	for _, r := range env.Response.Records {
		item := SubRequest{At: r.RequestAt}
		if r.UserAgent != nil {
			item.UserAgent = *r.UserAgent
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out, nil
}

// DeviceCount — сколько устройств зарегистрировано у учётки; -1 — панель
// не ответила.
func (c *Client) DeviceCount(ctx context.Context, ref UserRef) int {
	return c.hwidCount(ctx, ref)
}
