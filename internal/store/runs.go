package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"auto-check-in/internal/domain"
)

const runColumns = "id,COALESCE(account_id,''),account_name,site_name,action,trigger,status,attempt,created_at,started_at,finished_at,result"

func scanRun(row scanner) (domain.Run, error) {
	var r domain.Run
	var created, started, finished int64
	var result string
	err := row.Scan(&r.ID, &r.AccountID, &r.AccountName, &r.SiteName, &r.Action, &r.Trigger, &r.Status, &r.Attempt, &created, &started, &finished, &result)
	if err != nil {
		return r, mapError(err)
	}
	r.CreatedAt = time.UnixMilli(created).UTC()
	r.StartedAt = fromMillis(started)
	r.FinishedAt = fromMillis(finished)
	err = json.Unmarshal([]byte(result), &r.Result)
	return r, err
}
func getRun(ctx context.Context, q queryer, id string) (domain.Run, error) {
	return scanRun(q.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id=?", id))
}

func (s *Store) Run(ctx context.Context, id string) (domain.Run, error) {
	return getRun(ctx, s.db, id)
}

func insertRun(ctx context.Context, tx *sql.Tx, r domain.Run) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO runs(id,account_id,account_name,site_name,action,trigger,status,attempt,created_at,started_at,finished_at,result) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.ID, r.AccountID, r.AccountName, r.SiteName, r.Action, r.Trigger, r.Status, r.Attempt, millis(r.CreatedAt), ptrMillis(r.StartedAt), ptrMillis(r.FinishedAt), jsonText(r.Result))
	return mapError(err)
}
func (s *Store) Enqueue(ctx context.Context, id, trigger string, now time.Time) (domain.Run, error) {
	var r domain.Run
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	a, err := getAccount(ctx, tx, id)
	if err != nil {
		return r, err
	}
	if !a.Enabled {
		return r, domain.ErrDisabled
	}
	if a.ActiveRunID != "" {
		return r, domain.ErrBusy
	}
	deferRun := func(attempted bool, reason error) (domain.Run, error) {
		if err := scheduleNext(ctx, tx, a, now, attempted); err != nil {
			return r, err
		}
		if err := tx.Commit(); err != nil {
			return r, err
		}
		return r, reason
	}
	if a.Schedule.InCompletedCycle(now, a.LastSuccessAt) {
		if trigger == "scheduled" && a.NextRunAt != nil && !a.NextRunAt.After(now) {
			return deferRun(true, domain.ErrCooldown)
		}
		return r, domain.ErrCooldown
	}
	if cooldownActive(a, now) {
		if trigger == "scheduled" && a.NextRunAt != nil && !a.NextRunAt.After(now) {
			return deferRun(false, cooldownError(a))
		}
		return r, cooldownError(a)
	}
	attempts, err := dailyAttempts(ctx, tx, id, now)
	if err != nil {
		return r, err
	}
	if attempts > 0 && trigger == "manual" {
		return r, domain.ErrDailyLimit
	}
	if trigger == "scheduled" && (a.NextRunAt == nil || a.NextRunAt.After(now)) {
		return r, domain.ErrConflict
	}
	if trigger == "scheduled" {
		settings, e := getSettings(ctx, tx)
		if e != nil {
			return r, e
		}
		if attempts > 0 {
			if a.LastStatus != domain.Failed || attempts > settings.MaxRetries {
				return deferRun(true, domain.ErrDailyLimit)
			}
			trigger = "scheduled_retry"
		}
		todayAt := a.Schedule.ScheduledTime(now, a.ID)
		allowed := a.Schedule.WithinWindow(now) && !todayAt.After(now)
		if trigger == "scheduled_retry" {
			allowed = a.Schedule.WithinRetryWindow(now)
		}
		if !allowed {
			return deferRun(attempts > 0, domain.ErrConflict)
		}
	}
	site, err := getSite(ctx, tx, a.SiteID)
	if err != nil {
		return r, err
	}
	r = domain.Run{ID: domain.NewID(), AccountID: id, AccountName: a.Name, SiteName: site.Name, Action: "checkin", Trigger: trigger, Status: domain.Queued, Attempt: attempts + 1, CreatedAt: now.UTC()}
	if err = insertRun(ctx, tx, r); err != nil {
		return r, err
	}
	return r, tx.Commit()
}

func (s *Store) Claim(ctx context.Context, options domain.ClaimOptions) (*domain.Run, error) {
	now := options.Now
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	changed := false
	commit := func() error {
		err := tx.Commit()
		if err == nil && changed {
			s.queueRevision.Add(1)
		}
		return err
	}
	eligible := ""
	args := []any{options.AllowScheduled}
	excludedOrigins := options.ExcludedOrigins
	if len(excludedOrigins) > 0 {
		eligible = " AND site_id IN (SELECT id FROM sites WHERE json_extract(config,'$.base_url') NOT IN (" + strings.TrimSuffix(strings.Repeat("?,", len(excludedOrigins)), ",") + "))"
		for _, origin := range excludedOrigins {
			args = append(args, origin)
		}
	}
	if blocked := options.ExcludedTransports; len(blocked) > 0 {
		eligible += " AND site_id IN (SELECT id FROM sites WHERE json_extract(config,'$.transport') NOT IN (" + strings.TrimSuffix(strings.Repeat("?,", len(blocked)), ",") + "))"
		for _, transport := range blocked {
			args = append(args, transport)
		}
	}
	for {
		// Start from the small queue index, rather than joining each account's
		// entire history before filtering for queued work.
		pending, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+` FROM runs
WHERE status='queued' AND (? OR trigger IN ('manual','manual_retry'))
AND EXISTS (SELECT 1 FROM accounts WHERE id=runs.account_id AND enabled=1`+eligible+`)
ORDER BY created_at,id LIMIT 1`, args...))
		if errors.Is(err, domain.ErrNotFound) {
			return nil, commit()
		}
		if err != nil {
			return nil, err
		}
		a, err := getAccount(ctx, tx, pending.AccountID)
		if err != nil {
			return nil, err
		}
		if cooldownActive(a, now) {
			changed = true
			result := domain.Result{Status: domain.Cancelled, Message: cooldownError(a).Error(), Evidence: "rate_limit_deferred"}
			if _, err = tx.ExecContext(ctx, "UPDATE runs SET status='cancelled',finished_at=?,result=? WHERE id=?", millis(now), jsonText(result), pending.ID); err != nil {
				return nil, err
			}
			if a.NextRunAt != nil {
				if err = scheduleNext(ctx, tx, a, now, false); err != nil {
					return nil, err
				}
			}
			continue
		}
		attempts, err := dailyAttempts(ctx, tx, a.ID, now)
		if err != nil {
			return nil, err
		}
		if pending.Trigger == "scheduled" || pending.Trigger == "scheduled_retry" {
			allowed := attempts == 0 && a.Schedule.WithinWindow(now) && !a.Schedule.ScheduledTime(now, a.ID).After(now)
			if pending.Trigger == "scheduled_retry" {
				settings, e := getSettings(ctx, tx)
				if e != nil {
					return nil, e
				}
				allowed = attempts > 0 && attempts <= settings.MaxRetries && a.LastStatus == domain.Failed && a.Schedule.WithinRetryWindow(now)
			}
			if !allowed || a.Schedule.InCompletedCycle(now, a.LastSuccessAt) {
				changed = true
				result := domain.Result{Status: domain.Cancelled, Message: "排队计划已过期，按每日窗口重新安排", Evidence: "schedule_deferred"}
				if _, err = tx.ExecContext(ctx, "UPDATE runs SET status='cancelled',finished_at=?,result=? WHERE id=?", millis(now), jsonText(result), pending.ID); err != nil {
					return nil, err
				}
				if err = scheduleNext(ctx, tx, a, now, attempts > 0); err != nil {
					return nil, err
				}
				continue
			}
		}
		// Queueing may precede a Beijing day boundary. Count attempts when the
		// task actually starts, so yesterday's manual retries do not spend today's budget.
		pending.Attempt = attempts + 1
		if _, err = tx.ExecContext(ctx, "UPDATE runs SET status='running',started_at=?,attempt=? WHERE id=? AND status='queued'", millis(now), pending.Attempt, pending.ID); err != nil {
			return nil, err
		}
		if err = commit(); err != nil {
			return nil, err
		}
		started := time.UnixMilli(millis(now)).UTC()
		pending.Status, pending.StartedAt = domain.Running, &started
		return &pending, nil
	}
}

func (s *Store) Finish(ctx context.Context, id string, result domain.Result, c *domain.Credentials, settings domain.Settings, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := getRun(ctx, tx, id)
	if err != nil {
		return err
	}
	if r.Action != "checkin" {
		return domain.ErrConflict
	}
	if r.Status != domain.Running {
		// A commit can succeed even if its caller loses the completion response.
		// Retrying a terminal write must not overwrite it or remain pending forever.
		if r.FinishedAt != nil {
			return nil
		}
		return domain.ErrConflict
	}
	a, err := getAccount(ctx, tx, r.AccountID)
	if err != nil {
		return err
	}
	nextMillis, notBefore := resultSchedule(a, r, result, settings, now)
	lastSuccess := ptrMillis(a.LastSuccessAt)
	if result.Complete() {
		lastSuccess = millis(now)
	}
	if c != nil {
		if err = s.updateCredentials(ctx, tx, a.ID, *c, now); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE accounts SET next_run_at=?,last_run_at=?,last_success_at=?,last_status=?,last_message=?,retry_not_before=? WHERE id=?`,
		nextMillis, millis(now), lastSuccess, result.Status, result.Message, notBefore, a.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE runs SET status=?,finished_at=?,result=? WHERE id=?", result.Status, millis(now), jsonText(result), id); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) CancelQueued(ctx context.Context, id string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := getRun(ctx, tx, id)
	if err != nil {
		return err
	}
	if r.Status != domain.Queued {
		return domain.ErrConflict
	}
	a, err := getAccount(ctx, tx, r.AccountID)
	if err != nil {
		return err
	}
	result := domain.Result{Status: domain.Cancelled, Message: "任务已取消"}
	if _, err = tx.ExecContext(ctx, "UPDATE runs SET status='cancelled',finished_at=?,result=? WHERE id=?", millis(now), jsonText(result), id); err != nil {
		return err
	}
	// Cancelling a manual queue entry must preserve a future automatic plan or
	// an account paused for review. Only an already-due plan needs moving to
	// prevent the scheduler from immediately recreating the cancelled task.
	if a.NextRunAt != nil && !a.NextRunAt.After(now) {
		attempts, e := dailyAttempts(ctx, tx, a.ID, now)
		if e != nil {
			return e
		}
		if err = scheduleNext(ctx, tx, a, now, attempts > 0); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) BeginLogin(ctx context.Context, id string, now time.Time) (domain.Run, error) {
	var r domain.Run
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	a, err := getAccount(ctx, tx, id)
	if err != nil {
		return r, err
	}
	if a.ActiveRunID != "" {
		return r, domain.ErrBusy
	}
	site, err := getSite(ctx, tx, a.SiteID)
	if err != nil {
		return r, err
	}
	start := now.UTC()
	r = domain.Run{ID: domain.NewID(), AccountID: id, AccountName: a.Name, SiteName: site.Name, Action: "login", Trigger: "manual", Status: domain.WaitingUser, Attempt: 1, CreatedAt: start, StartedAt: &start}
	if err = insertRun(ctx, tx, r); err != nil {
		return r, err
	}
	return r, tx.Commit()
}
func (s *Store) FinishLogin(ctx context.Context, id string, c *domain.Credentials, status, message string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := getRun(ctx, tx, id)
	if err != nil {
		return err
	}
	if r.Action != "login" {
		return domain.ErrConflict
	}
	if r.Status != domain.WaitingUser {
		if r.FinishedAt != nil {
			return nil
		}
		return domain.ErrConflict
	}
	if c != nil {
		a, err := getAccount(ctx, tx, r.AccountID)
		if err != nil {
			return err
		}
		if err = s.updateCredentials(ctx, tx, a.ID, *c, now); err != nil {
			return err
		}
		attempts, e := dailyAttempts(ctx, tx, a.ID, now)
		if e != nil {
			return e
		}
		next := a.RespectCooldown(a.Schedule.Next(now, a.ID, attempts > 0))
		nextAt, status, message := millis(next), "ready", ""
		if a.LastStatus == domain.Unverified || a.LastStatus == domain.Interrupted {
			nextAt = 0
			status = a.LastStatus
			message = a.LastMessage
		}
		if _, err = tx.ExecContext(ctx, "UPDATE accounts SET next_run_at=?,last_status=?,last_message=? WHERE id=?", nextAt, status, message, a.ID); err != nil {
			return err
		}
	}
	result := domain.Result{Status: status, Message: message, Evidence: "manual_session"}
	if _, err = tx.ExecContext(ctx, "UPDATE runs SET status=?,finished_at=?,result=? WHERE id=?", status, millis(now), jsonText(result), id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Runs(ctx context.Context, f domain.RunFilter) (domain.RunPage, error) {
	page := domain.RunPage{Items: []domain.Run{}}
	where := " WHERE 1=1"
	args := []any{}
	if f.AccountID != "" {
		where += " AND account_id=?"
		args = append(args, f.AccountID)
	}
	if f.Status != "" {
		where += " AND status=?"
		args = append(args, f.Status)
	}
	if f.Action != "" {
		where += " AND action=?"
		args = append(args, f.Action)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM runs"+where, args...).Scan(&page.Total); err != nil {
		return page, err
	}
	if f.Limit < 1 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := s.db.QueryContext(ctx, "SELECT "+runColumns+" FROM runs"+where+" ORDER BY created_at DESC,id DESC LIMIT ? OFFSET ?", args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, r)
	}
	return page, rows.Err()
}

func (s *Store) Recover(ctx context.Context, now time.Time) error {
	if err := s.checkAccountSecret(ctx); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result := domain.Result{Status: domain.Interrupted, Message: "上次进程在操作完成前退出；请核对站点结果后手动重试", Evidence: "process_recovery"}
	if _, err = tx.ExecContext(ctx, `UPDATE accounts SET last_status='interrupted',last_message=?,next_run_at=0 WHERE id IN(SELECT account_id FROM runs WHERE status IN('running','waiting_user'))`, result.Message); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE runs SET status='interrupted',finished_at=?,result=? WHERE status IN('running','waiting_user')", millis(now), jsonText(result)); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Prune(ctx context.Context, cutoff time.Time) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM runs WHERE finished_at>0 AND finished_at<?", millis(cutoff))
	if err != nil {
		return err
	}
	removed, err := result.RowsAffected()
	if err != nil || removed == 0 {
		return err
	}
	// Reclaim the WAL after actual retention work. Main-database free pages are
	// reused by SQLite; a full VACUUM would unnecessarily block normal tasks.
	_, err = s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}
