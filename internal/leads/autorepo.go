package leads

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/notion"
)

// EnsureDatabases finds the "Leads" and "Activities" databases on the parent
// page, creating any that are missing. It is safe to run on every start.
func EnsureDatabases(ctx context.Context, c *notion.Client, parentPage string) (leadsDB, actDB string, err error) {
	dbs, err := c.ChildDatabases(ctx, parentPage)
	if err != nil {
		return "", "", fmt.Errorf("reading the Notion page (is it shared with your integration?): %w", err)
	}
	leadsDB, actDB = dbs["Leads"], dbs["Activities"]
	if leadsDB == "" {
		if leadsDB, err = c.CreateDatabase(ctx, parentPage, "Leads", LeadsSchema()); err != nil {
			return "", "", fmt.Errorf("creating the Leads database: %w", err)
		}
	}
	if actDB == "" {
		if actDB, err = c.CreateDatabase(ctx, parentPage, "Activities", ActivitiesSchema(leadsDB)); err != nil {
			return "", "", fmt.Errorf("creating the Activities database: %w", err)
		}
	}
	return strings.ReplaceAll(leadsDB, "-", ""), strings.ReplaceAll(actDB, "-", ""), nil
}

// AutoNotionRepo resolves its database IDs from a parent page on first use
// (finding or creating them), so a deploy needs only the token and the page.
type AutoNotionRepo struct {
	C      *notion.Client
	Parent string

	mu       sync.Mutex
	repo     *NotionRepo
	lastFail time.Time
}

func (a *AutoNotionRepo) get(ctx context.Context) (*NotionRepo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.repo != nil {
		return a.repo, nil
	}
	if time.Since(a.lastFail) < 10*time.Second {
		return nil, fmt.Errorf("notion setup failed recently; retrying shortly")
	}
	l, act, err := EnsureDatabases(ctx, a.C, a.Parent)
	if err != nil {
		a.lastFail = time.Now()
		return nil, err
	}
	a.repo = &NotionRepo{C: a.C, LeadsDB: l, ActivityDB: act}
	return a.repo, nil
}

func (a *AutoNotionRepo) ListLeads(ctx context.Context, since time.Time) ([]Lead, error) {
	r, err := a.get(ctx)
	if err != nil {
		return nil, err
	}
	return r.ListLeads(ctx, since)
}

func (a *AutoNotionRepo) CreateLead(ctx context.Context, l Lead) (Lead, error) {
	r, err := a.get(ctx)
	if err != nil {
		return Lead{}, err
	}
	return r.CreateLead(ctx, l)
}

func (a *AutoNotionRepo) UpdateLead(ctx context.Context, l Lead) (Lead, error) {
	r, err := a.get(ctx)
	if err != nil {
		return Lead{}, err
	}
	return r.UpdateLead(ctx, l)
}

func (a *AutoNotionRepo) ArchiveLead(ctx context.Context, id string) error {
	r, err := a.get(ctx)
	if err != nil {
		return err
	}
	return r.ArchiveLead(ctx, id)
}

func (a *AutoNotionRepo) ListActivities(ctx context.Context, leadID string) ([]Activity, error) {
	r, err := a.get(ctx)
	if err != nil {
		return nil, err
	}
	return r.ListActivities(ctx, leadID)
}

func (a *AutoNotionRepo) CreateActivity(ctx context.Context, act Activity) (Activity, error) {
	r, err := a.get(ctx)
	if err != nil {
		return Activity{}, err
	}
	return r.CreateActivity(ctx, act)
}
