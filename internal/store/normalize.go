package store

import (
	"context"
	"database/sql"
	"time"

	"auto-check-in/internal/domain"
)

// Upgrade old template defaults and equivalent origins in one transaction.
// Stored localStorage keys are normalized lazily when credentials are read.
func (s *Store) normalizeSites() error {
	sites, err := s.Sites(context.Background())
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, site := range sites {
		old := site
		site.Normalize()
		if site == old {
			continue
		}
		site.Version++
		if _, err := tx.Exec("UPDATE sites SET config=? WHERE id=?", jsonText(site), site.ID); err != nil {
			return err
		}
	}
	if err := resetLegacyVisits(context.Background(), tx, time.Now().UTC()); err != nil {
		return err
	}
	return tx.Commit()
}

// A legacy visit is historical evidence of a login, not of the new check-in.
// Keep that history, but do not let it suppress a real check-in after upgrading.
func resetLegacyVisits(ctx context.Context, tx *sql.Tx, now time.Time) error {
	rows, err := tx.QueryContext(ctx, accountSelect+` WHERE a.last_success_at>0
AND a.site_id IN (SELECT id FROM sites WHERE json_extract(config,'$.adapter')='anyrouter')
AND EXISTS (SELECT 1 FROM runs v WHERE v.account_id=a.id AND v.finished_at=a.last_success_at
AND v.action='checkin' AND json_extract(v.result,'$.evidence')='authenticated_visit')`)
	if err != nil {
		return err
	}
	var accounts []domain.Account
	for rows.Next() {
		a, scanErr := scanAccount(rows)
		if scanErr != nil {
			rows.Close()
			return scanErr
		}
		accounts = append(accounts, a)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, a := range accounts {
		// Preserve any newer failure, manual pause, active task or cooldown.
		if a.ActiveRunID == "" && a.LastRunAt != nil && a.LastRunAt.Equal(*a.LastSuccessAt) && (a.LastStatus == domain.Succeeded || a.LastStatus == domain.AlreadyDone) {
			a.LastStatus, a.LastMessage = "ready", "AnyRouter 已升级为主动签到，旧版访问记录不再视为今日签到完成"
			if a.NextRunAt != nil {
				next := a.RespectCooldown(a.Schedule.Next(now, a.ID, false))
				a.NextRunAt = &next
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE accounts SET last_success_at=0,next_run_at=?,last_status=?,last_message=? WHERE id=?", ptrMillis(a.NextRunAt), a.LastStatus, a.LastMessage, a.ID); err != nil {
			return err
		}
	}
	return nil
}
