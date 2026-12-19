package app

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"remnabot/internal/model"
	"remnabot/internal/tribute"
)

var errTributeLinkMissing = errors.New("tribute subscription link not found")

type tributeSubscriptionTaken struct {
	plan string
	old  bool
}

func (*tributeSubscriptionTaken) Error() string { return "subscription belongs to another plan" }

func (a *App) AdminWebTributeLinks() []model.AdminWebTributeLink {
	c := a.tributeCfg()
	items := make([]model.AdminWebTributeLink, 0, len(c.Links))
	for _, l := range c.Links {
		url := l.URL
		if l.Plan == model.PlanCodeBase && !l.Old {
			url = c.PayURL
		}
		items = append(items, model.AdminWebTributeLink{Plan: l.Plan, SubID: strconv.FormatInt(l.SubID, 10), Name: l.Name, Periods: l.Periods, URL: url, Old: l.Old})
	}
	return items
}

func (a *App) AdminWebTributeSubscriptions(ctx context.Context) ([]model.AdminWebTributeSubscription, error) {
	subs, err := a.tributeSubs(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]model.AdminWebTributeSubscription, 0, len(subs))
	for _, s := range subs {
		periods := []string{}
		for _, p := range s.Periods {
			if p.Period != "" {
				periods = append(periods, p.Period)
			}
		}
		items = append(items, model.AdminWebTributeSubscription{ID: strconv.FormatInt(s.ID, 10), Name: s.Name, Currency: s.Currency, Periods: periods})
	}
	return items, nil
}

func (a *App) editTribute(ctx context.Context, edit func(*model.TributeConfig) error) error {
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil || a.store == nil {
		return errors.New("configuration unavailable")
	}
	cfg, err := a.botCfg.Clone()
	if err != nil {
		return err
	}
	if err := edit(&cfg.Tribute); err != nil {
		return err
	}
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Tribute = cfg.Tribute
	return nil
}

func tributeBind(c *model.TributeConfig, code string, s tribute.Subscription) error {
	if other := c.LinkBySub(s.ID); other != nil && other.Plan != code {
		return &tributeSubscriptionTaken{plan: other.Plan, old: other.Old}
	}
	next := model.TributeLink{Plan: code, SubID: s.ID, Name: s.Name}
	for _, p := range s.Periods {
		if p.Period != "" {
			next.Periods = append(next.Periods, p.Period)
		}
	}
	prev := int64(0)
	if l := c.LinkFor(code); l != nil {
		prev = l.SubID
	} else {
		for _, l := range c.Links {
			if l.Plan == code && l.Old {
				prev = l.SubID
			}
		}
	}
	links := make([]model.TributeLink, 0, len(c.Links)+1)
	for _, l := range c.Links {
		if l.SubID == s.ID && l.SubID != 0 {
			if next.Name == "" && len(next.Periods) == 0 {
				next.Name, next.Periods = l.Name, l.Periods
			}
			if !l.Old {
				next.URL = l.URL
			}
			continue
		}
		if l.Plan == code && !l.Old {
			if l.SubID == 0 {
				next.URL = l.URL
				continue
			}
			l.Old, l.URL = true, ""
		}
		links = append(links, l)
	}
	c.Links = append(links, next)
	if code == model.PlanCodeBase && prev != 0 && prev != s.ID {
		c.PayURL = ""
	}
	return nil
}

func parseTributeSubscriptionID(value string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(value), "#"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid subscription ID")
	}
	return id, nil
}

// A manual ID can be saved without metadata when the provider cannot supply it.
func (a *App) tributeManualSubscription(ctx context.Context, id int64) tribute.Subscription {
	subs, _ := a.tributeSubs(ctx)
	for _, sub := range subs {
		if sub.ID == id {
			return sub
		}
	}
	return tribute.Subscription{ID: id}
}

func (a *App) setTributePlanURL(ctx context.Context, code, value string) error {
	return a.editTribute(ctx, func(c *model.TributeConfig) error {
		if code == model.PlanCodeBase {
			c.PayURL = value
		} else if link := c.LinkFor(code); link != nil {
			link.URL = value
		} else {
			c.Links = append(c.Links, model.TributeLink{Plan: code, URL: value})
		}
		return nil
	})
}

// Keep existing subscribers on their plan. The base plan's payment URL is separate.
func (a *App) unbindTribute(ctx context.Context, code string) error {
	return a.editTribute(ctx, func(c *model.TributeConfig) error {
		if c.LinkFor(code) == nil {
			return errTributeLinkMissing
		}
		links := c.Links[:0]
		for _, link := range c.Links {
			if link.Plan == code && !link.Old {
				if link.SubID == 0 {
					continue
				}
				link.Old, link.URL = true, ""
			}
			links = append(links, link)
		}
		c.Links = links
		return nil
	})
}

func (a *App) forgetTribute(ctx context.Context, subID int64) error {
	return a.editTribute(ctx, func(c *model.TributeConfig) error {
		if c.LinkBySub(subID) == nil {
			return errTributeLinkMissing
		}
		links := c.Links[:0]
		for _, link := range c.Links {
			if link.SubID != subID {
				links = append(links, link)
			}
		}
		c.Links = links
		return nil
	})
}

func (a *App) AdminWebTributeChange(ctx context.Context, action, code, value string) error {
	switch action {
	case "bind":
		if a.tributePlanRow(ctx, code) == nil {
			return errors.New("invalid plan")
		}
		id, err := parseTributeSubscriptionID(value)
		if err != nil {
			return err
		}
		s := a.tributeManualSubscription(ctx, id)
		return a.editTribute(ctx, func(c *model.TributeConfig) error { return tributeBind(c, code, s) })
	case "url":
		value = strings.TrimSpace(value)
		if a.tributePlanRow(ctx, code) == nil || !validButtonURL(value) {
			return errors.New("invalid plan or URL")
		}
		return a.setTributePlanURL(ctx, code, value)
	case "unbind":
		if !model.ValidPlanCode(code) {
			return errors.New("invalid plan")
		}
		return a.unbindTribute(ctx, code)
	case "forget":
		id, err := parseTributeSubscriptionID(value)
		if err != nil {
			return err
		}
		return a.forgetTribute(ctx, id)
	default:
		return errors.New("invalid action")
	}
}
