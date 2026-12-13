package settings

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"unicode"
)

type Store struct {
	DB      *sql.DB
	Version string
}

type Values struct {
	DashboardName string `json:"dashboardName"`
	Onboarding    bool   `json:"onboarding"`
	Hostname      string `json:"hostname"`
	Version       string `json:"version"`
}

type Update struct {
	DashboardName *string `json:"dashboardName"`
	Onboarding    *bool   `json:"onboarding"`
}

func (s Store) Read(ctx context.Context) (Values, error) {
	hostname, _ := os.Hostname()
	values := Values{Hostname: hostname, Version: s.Version}
	err := s.DB.QueryRowContext(ctx, "SELECT dashboard_name,onboarding FROM settings WHERE singleton=1").Scan(&values.DashboardName, &values.Onboarding)
	return values, err
}

func (u *Update) Validate() error {
	if u.DashboardName != nil {
		name := strings.TrimSpace(*u.DashboardName)
		if name == "" || len(name) > 80 || strings.ContainsFunc(name, unicode.IsControl) {
			return errors.New("dashboard name must be 1–80 bytes without control characters")
		}
		*u.DashboardName = name
	}
	return nil
}

func (s Store) Update(ctx context.Context, u Update) (Values, error) {
	_, err := s.DB.ExecContext(ctx, "UPDATE settings SET dashboard_name=COALESCE(?,dashboard_name),onboarding=COALESCE(?,onboarding) WHERE singleton=1", u.DashboardName, u.Onboarding)
	if err != nil {
		return Values{}, err
	}
	return s.Read(ctx)
}
