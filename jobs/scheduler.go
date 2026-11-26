package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/Ciptaaaa/Backend-ManagementInternal/services"
)

type SchedulerDeps struct {
	Log       *slog.Logger
	Loc       *time.Location
	Notif     *services.NotificationService
	Holiday   *services.HolidayService
	Dashboard *services.DashboardService
}

// Start menjalankan job terjadwal di latar belakang (ARCHITECTURE §6).
// Hanya dipanggil bila SCHEDULER_ENABLED=true.
func Start(ctx context.Context, d SchedulerDeps) {
	// Startup sync hari libur non-blocking (PRD §5.9).
	if d.Holiday != nil {
		go runSafe(d.Log, "holiday_sync_startup", func() {
			year := time.Now().In(d.Loc).Year()
			for _, y := range []int{year, year + 1} {
				if _, err := d.Holiday.Sync(ctx, y); err != nil {
					d.Log.Warn("holiday_sync_startup_failed", "year", y, "error", err.Error())
				}
			}
		})
	}

	if d.Notif != nil {
		go runTicker(ctx, d.Log, "notification_dispatch", time.Minute, func() {
			n, err := d.Notif.DispatchDue(ctx)
			if err != nil {
				d.Log.Error("notification_dispatch_error", "error", err.Error())
				return
			}
			if n > 0 {
				d.Log.Info("notification_dispatch_done", "processed", n)
			}
		})
	}

	if d.Dashboard != nil {
		go runDailyAt(ctx, d.Log, d.Loc, "audit_retention", 5, 0, func() {
			n, err := d.Dashboard.PurgeOldAuditLogs(ctx, 2)
			if err != nil {
				d.Log.Error("audit_retention_error", "error", err.Error())
				return
			}
			d.Log.Info("audit_retention_done", "deleted", n)
		})
	}
}

func runTicker(ctx context.Context, log *slog.Logger, name string, interval time.Duration, fn func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runSafe(log, name, fn)
		}
	}
}

func runDailyAt(ctx context.Context, log *slog.Logger, loc *time.Location, name string, hour, minute int, fn func()) {
	for {
		now := time.Now().In(loc)
		next := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, loc)
		if !next.After(now) {
			next = next.Add(24 * time.Hour)
		}
		timer := time.NewTimer(next.Sub(now))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			runSafe(log, name, fn)
		}
	}
}

func runSafe(log *slog.Logger, name string, fn func()) {
	defer func() {
		if r := recover(); r != nil && log != nil {
			log.Error("job_panicked", "job", name, "panic", r)
		}
	}()
	fn()
}
