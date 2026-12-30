package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	httpapp "rms/internal/app/http"
	"rms/internal/config"
	"rms/internal/lib/pinbox"
	"rms/internal/scheduler"
	"rms/internal/services/auth"
	"rms/internal/services/equipmentrequest"
	"rms/internal/services/equipmenttype"
	"rms/internal/services/executor"
	"rms/internal/services/files"
	"rms/internal/services/goodsrequest"
	"rms/internal/services/pricing"
	"rms/internal/services/markdown"
	"rms/internal/services/marketplace"
	"rms/internal/services/messagequeue"
	"rms/internal/services/onec"
	"rms/internal/services/photoreport"
	"rms/internal/services/position"
	"rms/internal/services/price"
	"rms/internal/services/pricetag"
	"rms/internal/services/product"
	"rms/internal/services/productcategory"
	"rms/internal/services/requestrule"
	"rms/internal/services/returnrequest"
	"rms/internal/services/role"
	"rms/internal/services/salesplan"
	"rms/internal/services/motivation"
	"rms/internal/services/schedule"
	"rms/internal/services/shelflife"
	"rms/internal/services/stock"
	"rms/internal/services/stopper"
	"rms/internal/services/storagegroup"
	"rms/internal/services/store"
	"rms/internal/services/storedir"
	"rms/internal/services/storeequipment"
	"rms/internal/services/supply"
	"rms/internal/services/temperature"
	"rms/internal/services/task"
	"rms/internal/services/territory"
	"rms/internal/services/user"
	"rms/internal/storage/postgres"
	"rms/internal/token"
)

type App struct {
	HTTPServer *httpapp.App
	storage    storage
	scheduler  *scheduler.Scheduler
}

type storage interface{ Stop() error }

func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	initCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	db, err := postgres.New(initCtx, cfg.Db, cfg.FirstAdminPwd)
	if err != nil {
		return nil, fmt.Errorf("initialize storage: %w", err)
	}
	objects, err := files.NewS3(cfg.S3Path, cfg.S3AccessKey, cfg.S3SecretKey, cfg.S3Bucket, cfg.S3Region)
	if err != nil {
		return nil, errors.Join(err, db.Stop())
	}
	fileService := files.New(db, objects)
	// Photos of markdowns live in the same S3 storage; it can also read them back (nil when no storage is configured).
	photos, _ := objects.(markdown.Objects)
	reportPhotos, _ := objects.(photoreport.Objects)
	markdowns := markdown.New(db, photos, cfg.Scheduler.Timezone)
	requestRules := requestrule.New(db, cfg.Scheduler.Timezone)
	supplies := supply.New(db, cfg.Scheduler.Timezone)
	tokens := token.NewJWTMaker(cfg.SigningKey)
	authService := auth.New(auth.Config{
		TokenTTL: cfg.TokenTTL, RefreshTokenTTL: cfg.RefreshTokenTTL, MaxLoginAttempts: cfg.MaxLoginAttempts, LoginBlockDuration: cfg.LoginBlockDuration,
	}, auth.Dependencies{Logger: log, Users: db, Sessions: db, Tokens: tokens})
	userService := user.New(log, db).WithPins(pinbox.New(cfg.SigningKey))
	storeService := store.New(log, db)
	productService := product.New(log, db)
	oneCService, err := onec.New(cfg.OneC, storeService)
	if err != nil {
		return nil, errors.Join(err, db.Stop())
	}
	oneCService.ConfigureInventory(db)
	priceService := price.New(db)
	marketplaces := marketplace.New(oneCService)
	productService.ConfigureInfo(db, marketplaces, cfg.Scheduler.Timezone)
	productService.ConfigureProductInfo(oneCService)
	location, err := time.LoadLocation(cfg.Scheduler.Timezone)
	if err != nil {
		return nil, errors.Join(err, db.Stop())
	}
	oneCService.ConfigureSales(db)
	oneCService.ConfigureReceipts(db)
	queue := messagequeue.New(db)
	returns := returnrequest.New(db, queue, oneCService, location)
	queueJob := queue.Job(log, map[string]messagequeue.Handler{
		returnrequest.Handler: returns.Process,
	})
	executors := executor.New(db, userService, cfg.Scheduler.Timezone)
	server := httpapp.New(httpapp.Config{
		TaskTimezone: cfg.Scheduler.Timezone, TokenTTL: cfg.TokenTTL, RefreshTokenTTL: cfg.RefreshTokenTTL, AppOrigins: cfg.AllowedAppOrigins(), Port: cfg.Port, Timeout: cfg.Timeout, IdleTimeout: cfg.IdleTimeout,
	}, httpapp.Dependencies{Returns: returns, Tasks: task.New(db), Roles: role.New(db), Positions: position.New(db), Files: fileService, Logger: log, Auth: authService, Users: userService, Tokens: tokens, Products: productService, Stores: storeService, Prices: priceService, Discounts: price.NewDiscounts(db, cfg.Scheduler.Timezone), Stoppers: stopper.New(db, cfg.Scheduler.Timezone), Storage: storagegroup.New(db), Equipment: equipmenttype.New(db), Models: equipmenttype.NewModels(db), Units: storeequipment.New(db), Temperature: temperature.New(db, cfg.Scheduler.Timezone), Repairs: equipmentrequest.New(db, cfg.Scheduler.Timezone), Executors: executors, Schedules: schedule.New(db, executors, cfg.Scheduler.Timezone), PhotoReports: photoreport.New(db, reportPhotos, cfg.Scheduler.Timezone), Markdowns: markdowns, Requests: goodsrequest.New(db, requestRules, cfg.Scheduler.Timezone), RequestRules: requestRules, ShelfLife: shelflife.New(db, cfg.Scheduler.Timezone), Pricing: pricing.New(db, cfg.Scheduler.Timezone), Territory: territory.New(db, cfg.Scheduler.Timezone), StoreDir: storedir.New(db), Franchise: db, Categories: productcategory.New(db), SalesPlans: salesplan.New(db, cfg.Scheduler.Timezone), Motivation: motivation.New(db, cfg.Scheduler.Timezone), Supplies: supplies, PriceTags: pricetag.New(db), Stocks: stock.New(db), ProductInfo: productService, Marketplace: marketplaces})
	jobs, err := newScheduler(ctx, log, cfg.Scheduler, db, oneCService, priceService, func(ctx context.Context) error {
		return productService.SyncGoods(ctx, oneCService)
	}, queueJob, returns.SyncActiveStatuses, func(ctx context.Context) error {
		return oneCService.SyncSales(ctx, time.Now().In(location))
	}, func(ctx context.Context) error {
		return oneCService.ResyncOrders(ctx, time.Now().In(location))
	}, markdownApproveJob(log, requestRules), func(ctx context.Context) error {
		return oneCService.SyncGoodsReceipts(ctx, func() time.Time { return time.Now().In(location) })
	}, supplyEnsureJob(log, supplies))
	if err != nil {
		return nil, errors.Join(err, db.Stop())
	}
	return &App{HTTPServer: server, storage: db, scheduler: jobs}, nil
}

func (a *App) Stop() error {
	httpErr := a.HTTPServer.Stop()
	if a.scheduler != nil {
		a.scheduler.Stop()
	}
	storageErr := a.storage.Stop()
	return errors.Join(httpErr, storageErr)
}

// Run supervises HTTP and releases resources on a signal or a listener failure.
func (a *App) Run(ctx context.Context) error {
	if a.scheduler != nil {
		a.scheduler.Start()
	}
	result := make(chan error, 1)
	go func() { result <- a.HTTPServer.Run() }()
	select {
	case err := <-result:
		return errors.Join(err, a.Stop())
	case <-ctx.Done():
		stopErr := a.Stop()
		return errors.Join(stopErr, <-result)
	}
}
