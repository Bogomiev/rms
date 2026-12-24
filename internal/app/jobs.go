package app

import (
	"context"
	"log/slog"
	"rms/internal/scheduler"
	"rms/internal/services/price"
	"rms/internal/services/task"
	"time"
)

type storeSyncer interface {
	price.TodayPriceChangesSource
	SyncStores(context.Context) error
	SyncPrices(context.Context) error
	SyncStocks(context.Context) error
}

func newScheduler(ctx context.Context, log *slog.Logger, cfg scheduler.Config, db sessionCleaner, oneC storeSyncer, prices *price.Service, goodsJob, queueJob, returnStatusJob, salesJob, ordersJob, markdownJob, receiptsJob, suppliesJob scheduler.Job) (*scheduler.Scheduler, error) {
	registry := map[string]scheduler.Job{
		"session_cleanup":   sessionCleanupJob(log, db),
		"store_sync":        oneC.SyncStores,
		"goods_sync":        goodsJob,
		"prices_sync":       oneC.SyncPrices,
		"stocks_sync_close": oneC.SyncStocks,
		"stocks_sync":       oneC.SyncStocks,
	}
	registry["today_price_changes_sync"] = func(ctx context.Context) error {
		return prices.SyncTodayPriceChanges(ctx, oneC)
	}
	jobs := make(map[string]scheduler.JobConfig, len(cfg.Jobs)+4)
	for name, job := range cfg.Jobs {
		jobs[name] = job
	}
	cfg.Jobs = jobs
	registry["message_queue"] = queueJob
	registry["return_status_sync"] = returnStatusJob
	registry["sales_sync"] = salesJob
	if _, exists := jobs["sales_sync"]; !exists {
		jobs["sales_sync"] = scheduler.JobConfig{Enabled: true, Schedule: "*/30 * * * *", Timeout: 5 * time.Minute}
	}
	// The e-com orders of the last days once more, at night: those cancelled later than sales_sync looks back (see
	// onec.ResyncOrders). Between the runs of sales_sync: they wait for each other.
	registry["orders_resync"] = ordersJob
	if _, exists := jobs["orders_resync"]; !exists {
		jobs["orders_resync"] = scheduler.JobConfig{Enabled: true, Schedule: "35 4 * * *", Timeout: 20 * time.Minute}
	}
	registry["markdown_approve"] = markdownJob
	// «Хозснабжение»: the windows of the weekly schedule ahead and the requests of the windows open today. Often, so that a
	// store has its form from the beginning of the day; a run with nothing to add changes nothing.
	registry["supplies_open"] = suppliesJob
	if _, exists := jobs["supplies_open"]; !exists {
		jobs["supplies_open"] = scheduler.JobConfig{Enabled: true, Schedule: "*/10 * * * *", Timeout: time.Minute}
	}
	// The receipts of goods of the stores (the task «Приёмка» of «АРМ ТУ»): every 10 minutes in the working hours, the
	// stores one by one (see onec.SyncGoodsReceipts).
	registry["goods_receipts_sync"] = receiptsJob
	if _, exists := jobs["goods_receipts_sync"]; !exists {
		jobs["goods_receipts_sync"] = scheduler.JobConfig{Enabled: true, Schedule: "*/10 7-22 * * *", Timeout: 9 * time.Minute}
	}
	if _, exists := jobs["message_queue"]; !exists {
		jobs["message_queue"] = scheduler.JobConfig{Enabled: true, Schedule: "@every 5s", Timeout: 2 * time.Minute}
	}
	if _, exists := jobs["return_status_sync"]; !exists {
		jobs["return_status_sync"] = scheduler.JobConfig{Enabled: true, Schedule: "@every 1m", Timeout: time.Minute}
	}
	if _, exists := jobs["markdown_approve"]; !exists {
		jobs["markdown_approve"] = scheduler.JobConfig{Enabled: true, Schedule: "@every 1m", Timeout: time.Minute}
	}
	if _, exists := jobs["today_price_changes_sync"]; !exists {
		jobs["today_price_changes_sync"] = scheduler.JobConfig{Enabled: true, Schedule: "0 * * * *", Timeout: 5 * time.Minute}
	}
	// At 23:30 (the time of the stores) the sellers still in the stores are gone out at the time of their last activity:
	// out of a shift nobody works, a seller who did not press «Выйти» does not stay in till the next day.
	if closer, ok := db.(sellerCloser); ok {
		registry["seller_close"] = sellerCloseJob(log, closer, cfg.Timezone)
		if _, exists := jobs["seller_close"]; !exists {
			jobs["seller_close"] = scheduler.JobConfig{Enabled: true, Schedule: "30 23 * * *", Timeout: time.Minute}
		}
	}
	if storage, ok := db.(task.Storage); ok {
		location, e := time.LoadLocation(cfg.Timezone)
		if e != nil {
			return nil, e
		}
		registry["task_generation"] = func(ctx context.Context) error { return task.New(storage).Generate(ctx, time.Now().In(location)) }
		if _, exists := jobs["task_generation"]; !exists {
			jobs["task_generation"] = scheduler.JobConfig{Enabled: true, Schedule: "0 7-21 * * *", Timeout: 5 * time.Minute}
		}
	}
	return scheduler.New(ctx, log, cfg, registry)
}

type sellerCloser interface {
	CloseSellers(context.Context, string) (int64, error)
}

// sellerCloseJob goes out the sellers still in the stores (see seller_close).
func sellerCloseJob(log *slog.Logger, closer sellerCloser, tz string) scheduler.Job {
	return func(ctx context.Context) error {
		count, err := closer.CloseSellers(ctx, tz)
		if err != nil {
			return err
		}
		if count > 0 {
			log.Info("sellers gone out at the end of the day", "count", count)
		}
		return nil
	}
}

type supplyEnsurer interface {
	Ensure(context.Context) (int64, error)
}

// supplyEnsureJob opens the requests of «Хозснабжение» by the schedule.
func supplyEnsureJob(log *slog.Logger, supplies supplyEnsurer) scheduler.Job {
	return func(ctx context.Context) error {
		count, err := supplies.Ensure(ctx)
		if err != nil {
			return err
		}
		if count > 0 {
			log.Info("supply requests opened by the schedule", "count", count)
		}
		return nil
	}
}

type markdownApprover interface {
	ApproveDue(context.Context) (int64, error)
}

// markdownApproveJob approves markdown positions pending for 20 minutes (see markdown.AutoApproveAfter).
func markdownApproveJob(log *slog.Logger, markdowns markdownApprover) scheduler.Job {
	return func(ctx context.Context) error {
		count, err := markdowns.ApproveDue(ctx)
		if err != nil {
			return err
		}
		if count > 0 {
			log.Info("markdowns approved automatically", "count", count)
		}
		return nil
	}
}
