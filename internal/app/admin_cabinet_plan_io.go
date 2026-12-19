package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"remnabot/internal/model"
)

type adminPlanImportPreview struct {
	plan    *model.Plan
	access  []model.PlanAccess
	state   []byte
	expires time.Time
	owner   string
}

func (a *App) planImportState(ctx context.Context, code string, p *model.Plan) ([]byte, error) {
	access, err := a.planAccessList(ctx, code)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(struct {
		Plan   *model.Plan
		Access []model.PlanAccess
	}{p, access})
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256(b)
	return h[:], nil
}

func (a *App) AdminWebPlanExport(ctx context.Context, code string) ([]byte, error) {
	a.plansMu.Lock()
	defer a.plansMu.Unlock()
	data, _, err := a.planExportData(ctx, code)
	return data, err
}

func (a *App) planImportTarget(ctx context.Context, p *model.Plan) (*model.Plan, []byte, error) {
	a.plansMu.Lock()
	defer a.plansMu.Unlock()
	existing, err := a.planByCode(ctx, p.Code)
	if err != nil {
		return nil, nil, err
	}
	if existing != nil && existing.Kind != p.Kind {
		return nil, nil, errPlanImportKind
	}
	state, err := a.planImportState(ctx, p.Code, existing)
	return existing, state, err
}

func (a *App) AdminWebPlanImportPreview(ctx context.Context, data []byte, owner string) (model.AdminWebPlanImportPreview, error) {
	var out model.AdminWebPlanImportPreview
	if len(data) == 0 || len(data) > planImportMaxBytes || owner == "" {
		return out, errors.New("invalid size or session")
	}
	p, access, err := parsePlanFile(data)
	if err != nil {
		return out, err
	}
	existing, state, err := a.planImportTarget(ctx, p)
	if err != nil {
		return out, err
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return out, err
	}
	nonce := hex.EncodeToString(random[:])
	now := time.Now()
	a.adminPlanImportMu.Lock()
	defer a.adminPlanImportMu.Unlock()
	if a.adminPlanImports == nil {
		a.adminPlanImports = map[string]adminPlanImportPreview{}
	}
	for k, v := range a.adminPlanImports {
		if !now.Before(v.expires) {
			delete(a.adminPlanImports, k)
		}
	}
	if len(a.adminPlanImports) >= 64 {
		return out, errors.New("too many previews")
	}
	a.adminPlanImports[nonce] = adminPlanImportPreview{p, access, state, now.Add(10 * time.Minute), owner}
	return model.AdminWebPlanImportPreview{Nonce: nonce, Code: p.Code, Name: p.Name, Kind: p.Kind, AccessCount: len(access), Overwrite: existing != nil, Base: p.Code == model.PlanCodeBase}, nil
}

func (a *App) AdminWebPlanImportCommit(ctx context.Context, nonce, owner string) error {
	a.adminPlanImportMu.Lock()
	p, ok := a.adminPlanImports[nonce]
	if ok && p.owner == owner {
		delete(a.adminPlanImports, nonce)
	}
	a.adminPlanImportMu.Unlock()
	if !ok || owner == "" || p.owner != owner || !time.Now().Before(p.expires) {
		return errors.New("preview expired")
	}
	return a.applyPlanImportChecked(ctx, p.plan, p.access, p.state)
}
