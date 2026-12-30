package httpapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	hdlr "rms/internal/app/http/handler"
	"rms/internal/domain/models"

	mwLogger "rms/internal/http-server/middleware/logger"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type App struct {
	log        *slog.Logger
	hTTPServer *http.Server
	address    string
}

type Config struct {
	TaskTimezone    string
	AppOrigins      []string
	TokenTTL        time.Duration
	RefreshTokenTTL time.Duration
	Port            int
	Timeout         time.Duration
	IdleTimeout     time.Duration
}

type Dependencies struct {
	Returns      hdlr.ReturnRequestService
	Tasks        hdlr.TaskService
	Roles        hdlr.RoleService
	Positions    hdlr.PositionService
	Files        hdlr.FileService
	Discounts    hdlr.DiscountService
	Stoppers     hdlr.StopperService
	Storage      hdlr.StorageGroupService
	Equipment    hdlr.EquipmentTypeService
	Models       hdlr.EquipmentModelService
	Units        hdlr.StoreEquipmentService
	Temperature  hdlr.TemperatureService
	Schedules    hdlr.ScheduleService
	PhotoReports hdlr.PhotoReportService
	Repairs      hdlr.EquipmentRequestService
	Executors    hdlr.ExecutorService
	Markdowns    hdlr.MarkdownService
	Requests     hdlr.GoodsRequestService
	ShelfLife    hdlr.ShelfLifeService
	RequestRules hdlr.RequestRuleService
	Pricing      hdlr.PricingService
	SalesPlans   hdlr.SalesPlanService
	Motivation   hdlr.MotivationService
	Supplies     hdlr.SupplyService
	Territory    hdlr.TerritoryService
	StoreDir     hdlr.StoreDirectoryService
	Franchise    hdlr.FranchiseService
	Categories   hdlr.ProductCategoryService
	PriceTags    hdlr.PriceTagService
	Prices       hdlr.PriceService
	Stocks       hdlr.StockService
	ProductInfo  hdlr.ProductInfoService
	Marketplace  hdlr.MarketplaceService
	Logger       *slog.Logger
	Auth         hdlr.AuthService
	Users        hdlr.UserService
	Tokens       hdlr.TokenVerifier
	Products     hdlr.ProductService
	Stores       hdlr.StoreService
}

func New(cfg Config, deps Dependencies) *App {
	router := chi.NewRouter()
	initMiddlewares(router, deps.Logger)
	handler := hdlr.NewHandler(deps.Auth, deps.Users)
	handler.Configure(deps.Products, deps.Stores, cfg.TokenTTL, cfg.RefreshTokenTTL)
	handler.ConfigurePriceStock(deps.Prices, deps.Stocks)
	handler.ConfigureDiscounts(deps.Discounts)
	handler.ConfigureStoppers(deps.Stoppers)
	handler.ConfigureStorageGroups(deps.Storage)
	handler.ConfigureEquipmentTypes(deps.Equipment)
	handler.ConfigureEquipmentModels(deps.Models)
	handler.ConfigureStoreEquipment(deps.Units)
	handler.ConfigureTemperatures(deps.Temperature)
	handler.ConfigureSchedules(deps.Schedules)
	handler.ConfigurePhotoReports(deps.PhotoReports)
	handler.ConfigureEquipmentRequests(deps.Repairs, deps.Executors)
	handler.ConfigureMarkdowns(deps.Markdowns)
	handler.ConfigureGoodsRequests(deps.Requests)
	handler.ConfigureShelfLife(deps.ShelfLife)
	handler.ConfigureRequestRules(deps.RequestRules)
	handler.ConfigurePricing(deps.Pricing)
	handler.ConfigureSalesPlans(deps.SalesPlans)
	handler.ConfigureMotivation(deps.Motivation)
	handler.ConfigureSupplies(deps.Supplies)
	handler.ConfigureTerritory(deps.Territory)
	handler.ConfigureStoreDirectory(deps.StoreDir)
	handler.ConfigureFranchise(deps.Franchise)
	handler.ConfigureProductCategories(deps.Categories)
	handler.ConfigurePriceTags(deps.PriceTags)
	handler.ConfigureProductInfo(deps.ProductInfo, deps.Marketplace)
	handler.ConfigureFiles(deps.Files)
	handler.ConfigureRoles(deps.Roles)
	handler.ConfigurePositions(deps.Positions)
	handler.ConfigureTasks(deps.Tasks)
	handler.ConfigureReturns(deps.Returns)
	handler.ConfigureTaskTimezone(cfg.TaskTimezone)
	tokenMaker := deps.Tokens
	handler.ConfigureSecurity(tokenMaker)
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/MarketplaceData", handler.MarketplaceData)
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/product_info", handler.ProductInfo)
	router.Get("/usertokenvalid", handler.UserTokenValid)
	router.Get("/version", handler.Version)
	router.Get("/discounts", handler.Discounts)
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/products", handler.Products)
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/product_hierarchy", handler.ProductHierarchy)
	// The own product hierarchy (from a file of Excel, besides the hierarchy of 1C): read by everyone signed in, loaded from a
	// file of Excel by the administration (a load replaces the whole hierarchy).
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/product_categories", handler.ProductCategories)
	router.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Put("/product_categories", handler.ReplaceProductCategories)
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/stores", handler.Stores)
	// A testing store sees what is hidden from the others (any signed-in user: the site of the store asks).
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/stores/{id}/testing", handler.StoreTesting)

	router.Route("/admin/stores", func(r chi.Router) {
		r.Use(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth))
		r.Get("/", handler.AdminStores)
		r.Put("/", handler.PatchStores)
		r.Put("/{id}", handler.PatchStore)
	})
	// The stores directory of the administration: the stores with the status, the format, the region, the territorial
	// manager, the owner, the hours and the special days; the owners of the stores.
	router.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Get("/admin/store_directory", handler.StoreDirectory)
	// The regions of the stores (the administration): added, renamed, deleted while no store has them.
	router.Route("/admin/regions", func(r chi.Router) {
		r.Use(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth))
		r.Get("/", handler.Regions)
		r.Post("/", handler.SaveRegion)
		r.Put("/{id}", handler.SaveRegion)
		r.Delete("/{id}", handler.DeleteRegion)
	})
	router.Route("/admin/store_owners", func(r chi.Router) {
		r.Use(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth))
		r.Get("/", handler.StoreOwners)
		r.Post("/", handler.SaveStoreOwner)
		r.Put("/{id}", handler.SaveStoreOwner)
		r.Delete("/{id}", handler.DeleteStoreOwner)
	})

	// Stopper management is a separate service for admins and the roles given «Стопперы» (the manager role).
	router.Route("/stoppers", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.StopperManagerOnly)
		r.Get("/", handler.StopperList)
		r.Post("/", handler.CreateStopper)
		r.Put("/{id}", handler.SaveStopper)
		r.Delete("/{id}", handler.DeleteStopper)
		r.Get("/positions", handler.StopperPositions)
		r.Post("/positions", handler.AddStopperPosition)
		r.Put("/positions/stopper", handler.SetPositionsStopper)
		r.Put("/positions/period", handler.SetPositionsPeriod)
		r.Get("/products", handler.StopperProducts)
	})
	// The equipment (storage groups, equipment types and models, units in the stores): for admins and the roles given
	// «Оборудование» in the administration.
	equipment := []func(http.Handler) http.Handler{hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppEquipment)}
	router.Route("/storage_groups", func(r chi.Router) {
		r.Use(equipment...)
		r.Get("/", handler.StorageGroupList)
		r.Post("/", handler.CreateStorageGroup)
		r.Get("/products", handler.StorageGroupProducts)
		r.Put("/products", handler.SetProductsStorageGroup)
		// The storage group by the own product hierarchy (loaded in the administration).
		r.Get("/hierarchy", handler.StorageHierarchy)
		r.Put("/hierarchy", handler.SetHierarchyStorageGroup)
		r.Put("/{id}", handler.SaveStorageGroup)
		r.Delete("/{id}", handler.DeleteStorageGroup)
	})
	router.Route("/equipment_types", func(r chi.Router) {
		r.Use(equipment...)
		r.Get("/", handler.EquipmentTypeList)
		r.Post("/", handler.CreateEquipmentType)
		r.Put("/{id}", handler.SaveEquipmentType)
		r.Delete("/{id}", handler.DeleteEquipmentType)
	})
	router.Route("/equipment_models", func(r chi.Router) {
		r.Use(equipment...)
		r.Get("/", handler.EquipmentModelList)
		r.Post("/", handler.CreateEquipmentModel)
		r.Put("/{id}", handler.SaveEquipmentModel)
		r.Delete("/{id}", handler.DeleteEquipmentModel)
	})
	// Units of equipment in the stores: GET /?store_id= lists the units of a store, /stores — the stores with their counts.
	router.Route("/store_equipment", func(r chi.Router) {
		r.Use(equipment...)
		r.Get("/", handler.StoreEquipmentList)
		r.Get("/stores", handler.EquipmentStoreList)
		r.Post("/", handler.CreateStoreEquipment)
		r.Put("/layout", handler.SaveStoreLayout)
		r.Put("/{id}", handler.SaveStoreEquipment)
		r.Delete("/{id}", handler.DeleteStoreEquipment)
	})
	// «Журналы температур»: the office — for admins and the roles given «Оборудование»; the journal of today of a store and
	// its checks — for any signed-in user (the panel of the store).
	router.Route("/temperatures", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth))
		r.Get("/store", handler.TemperatureStore)
		r.Post("/store", handler.SaveTemperatures)
		r.Group(func(r chi.Router) {
			r.Use(handler.AppAccess(models.AppEquipment))
			r.Get("/", handler.TemperatureDay)
			r.Get("/stores/{store}", handler.TemperatureSheet)
			r.Get("/units/{id}", handler.TemperatureLog)
		})
	})
	// «Заявки» of the equipment: the office — for admins and the roles given «Оборудование»; the requests of a store — for any
	// signed-in user; the page of a technician — for the roles given it.
	router.Route("/equipment_requests", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth))
		r.Get("/store", handler.StoreEquipmentRequests)
		r.Group(func(r chi.Router) {
			r.Use(handler.AppAccess(models.AppEquipmentService))
			r.Get("/service", handler.TechnicianRequests)
			r.Get("/service/{id}", handler.TechnicianCard)
			r.Put("/service/{id}", handler.ActEquipmentRequest)
			r.Get("/service/units/{id}", handler.TechnicianUnit)
		})
		r.Group(func(r chi.Router) {
			r.Use(handler.AppAccess(models.AppEquipment))
			r.Get("/", handler.EquipmentRequests)
			r.Get("/{id}", handler.EquipmentRequest)
			r.Put("/{id}/assign", handler.AssignEquipmentRequest)
			r.Post("/contractors", handler.SaveEquipmentContractor)
			r.Put("/contractors/{id}", handler.SaveEquipmentContractor)
		})
	})
	// «Графики и табели» of «АРМ ТУ».
	router.Route("/schedules", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppTerritory))
		r.Get("/", handler.Schedule)
		r.Put("/shifts", handler.SaveShifts)
		r.Post("/people", handler.AddSchedulePerson)
		r.Put("/people/{id}", handler.SaveSchedulePerson)
		r.Put("/timesheets", handler.SaveTimesheetDay)
		r.Delete("/timesheets/{id}/{day}", handler.ResetTimesheetDay)
		r.Post("/exports", handler.ExportTimesheets)
	})
	// «Фотоотчёты»: a store shoots (any signed-in user), «АРМ ТУ» checks and sets what to shoot.
	router.Route("/photo_reports", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth))
		r.Get("/store", handler.StorePhotoReports)
		r.Get("/photos/{photo}/content", handler.PhotoShotContent)
		r.Post("/{id}/photos", handler.AddPhotoShot)
		r.Delete("/{id}/photos/{photo}", handler.DeletePhotoShot)
		r.Put("/{id}/skip", handler.SkipPhotoObject)
		r.Put("/{id}/late", handler.LatePhotoReport)
		r.Post("/{id}/send", handler.SendPhotoReport)
		r.Group(func(r chi.Router) {
			r.Use(handler.AppAccess(models.AppTerritory))
			r.Get("/", handler.PhotoDay)
			r.Get("/config", handler.PhotoConfig)
			r.Put("/config/stores", handler.SetPhotoStores)
			r.Post("/config/areas", handler.AddPhotoArea)
			r.Put("/config/areas/{id}", handler.SavePhotoArea)
			r.Delete("/config/areas/{id}", handler.DeletePhotoArea)
			r.Get("/{id}", handler.PhotoReport)
			r.Put("/{id}/check", handler.CheckPhotoReport)
		})
	})
	// «Исполнители» of the administration: the people with their badges, and what they did for a period.
	router.Route("/admin/executors", func(r chi.Router) {
		r.Use(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth))
		r.Get("/", handler.Executors)
		r.Get("/people", handler.ExecutorPeople)
		r.Post("/people", handler.AddExecutor)
		r.Put("/people/{id}", handler.SaveExecutor)
		r.Delete("/people/{id}", handler.DeleteExecutor)
		r.Post("/people/{id}/badge", handler.ReissueBadge)
		r.Post("/printed", handler.PrintedBadges)
	})
	// Sales plans of the stores by month: uploaded from Excel and corrected by hand; for admins and the roles given
	// «Планы продаж».
	router.Route("/sales_plans", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppSalesPlans))
		r.Get("/", handler.SalesPlanYear)
		r.Get("/log", handler.SalesPlanLog)
		r.Get("/days", handler.SalesPlanDays)
		r.Put("/days", handler.SplitSalesPlan)
		r.Post("/generate", handler.GenerateSalesPlan)
		r.Get("/weekdays", handler.SalesWeekdays)
		r.Post("/import", handler.ImportSalesPlan)
		r.Put("/plan", handler.EditSalesPlan)
	})
	// «Планы продаж» → «Мотивационные акции»: for admins and the roles given «Планы продаж»; the files of the actions
	// and the widget of a store — for any signed-in user (the dashboard of the store).
	router.Route("/motivation", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth))
		r.Get("/store", handler.MotivationStore)
		r.Get("/files/{file}", handler.MotivationFileContent)
		r.Group(func(r chi.Router) {
			r.Use(handler.AppAccess(models.AppSalesPlans))
			r.Get("/", handler.MotivationList)
			r.Post("/", handler.SaveMotivation)
			r.Put("/{id}", handler.SaveMotivation)
			r.Put("/{id}/results", handler.SetMotivationResults)
			r.Delete("/{id}", handler.DeleteMotivation)
			r.Get("/products", handler.MotivationProducts)
			r.Post("/files", handler.AddMotivationFile)
		})
	})
	// «Хозснабжение»: the requests of the stores for stationery and household goods. The office — for admins and the roles
	// given «Хозснабжение»; the tile of a store and the photos — for any signed-in user; the picking — for the roles given it.
	router.Route("/supplies", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth))
		r.Get("/items/{id}/photo", handler.SupplyPhoto)
		r.Get("/store", handler.SupplyStore)
		r.Put("/store/{id}/draft", handler.SupplyDraft(false))
		r.Put("/store/{id}/submit", handler.SupplyDraft(true))
		r.Put("/store/{id}/edit", handler.EditSupplyRequest)
		r.Put("/store/{id}/accept", handler.AcceptSupplyRequest)
		r.Group(func(r chi.Router) {
			r.Use(handler.AppAccess(models.AppSuppliesPicking))
			r.Get("/picking", handler.SupplyQueue)
			r.Post("/picking/badge", handler.SupplyPickerByBadge)
			r.Get("/picking/{id}", handler.FindSupplyRequest)
			r.Put("/picking/{id}/lines/{item}", handler.MarkSupplyLine)
			r.Put("/picking/{id}/ship", handler.ShipSupplyRequest)
			r.Put("/picking/{id}/undo", handler.UndoSupplyRequest)
		})
		r.Group(func(r chi.Router) {
			r.Use(handler.AppAccess(models.AppSupplies))
			r.Get("/setup", handler.SupplySetup)
			r.Post("/categories", handler.SaveSupplyCategory)
			r.Put("/categories/{id}", handler.SaveSupplyCategory)
			r.Put("/categories/{id}/move", handler.MoveSupplyCategory)
			r.Delete("/categories/{id}", handler.DeleteSupplyCategory)
			r.Post("/items", handler.SaveSupplyItem)
			r.Put("/items/{id}", handler.SaveSupplyItem)
			r.Put("/items/{id}/settings", handler.PatchSupplyItem)
			r.Delete("/items/{id}", handler.DeleteSupplyItem)
			r.Post("/groups", handler.SaveSupplyGroup)
			r.Put("/groups/{id}", handler.SaveSupplyGroup)
			r.Put("/groups/{id}/restore", handler.RestoreSupplyDay)
			r.Delete("/groups/{id}", handler.DeleteSupplyGroup)
			r.Get("/schedule", handler.SupplySchedule)
			r.Post("/windows", handler.SaveSupplyWindow)
			r.Put("/windows/{id}", handler.SaveSupplyWindow)
			r.Delete("/windows/{id}", handler.DeleteSupplyWindow)
			r.Get("/requests", handler.SupplyRequests)
			r.Post("/requests", handler.CreateSupplyRequest)
			r.Put("/requests/next", handler.SupplyNext)
			r.Post("/requests/print", handler.SupplyPrint)
			r.Get("/requests/{id}", handler.SupplyRequest)
			r.Delete("/requests/{id}", handler.DeleteSupplyRequest)
			r.Put("/requests/{id}/line", handler.SetSupplyLine)
			r.Put("/requests/{id}/submit", handler.SubmitSupplyRequest)
			r.Put("/requests/{id}/back", handler.BackSupplyRequest)
			r.Put("/requests/{id}/return", handler.ReturnSupplyRequest)
			r.Put("/requests/{id}/extend", handler.ExtendSupplyRequest)
		})
	})
	// The sales of a store today and yesterday against the plan, for the dashboard widget (any signed-in user).
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/sales/store", handler.StoreSales)
	// The rating of the stores of the network since the 1st, for the widget (any signed-in user).
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/sales/rating", handler.SalesRating)
	// The monitoring of all the open stores («АРМ ТУ»): for admins and the roles given «АРМ ТУ».
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppTerritory)).Get("/sales/stores", handler.StoreMonitor)
	// The sales of a store by hour (the store card of «АРМ ТУ»).
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppTerritory)).Get("/sales/stores/{id}/hours", handler.StoreHours)
	// The sales of a store by day of the month (the store card of «АРМ ТУ» in the month).
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppTerritory)).Get("/sales/stores/{id}/days", handler.StoreDays)
	// The card of a store in «АРМ ТУ» (the stores directory): read and changed by everyone given «АРМ ТУ».
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppTerritory)).Get("/sales/stores/{id}/card", handler.StoreCard)
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppTerritory)).Put("/sales/stores/{id}/card", handler.PatchStoreCard)
	// «АРМ УФ»: the monitoring of «АРМ ТУ» of the stores of the owner (franchise) given to the user in the administration.
	router.Route("/franchise/stores", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppFranchise))
		r.Get("/", handler.FranchiseStores)
		r.Get("/{id}/hours", handler.FranchiseStoreHours)
		r.Get("/{id}/days", handler.FranchiseStoreDays)
		r.Get("/{id}/card", handler.FranchiseStoreCard)
	})
	// A seller of a store comes in or out (the site of the store; any signed-in user); the favourite stores of the user.
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Post("/sellers/events", handler.SellerEvent)
	// The badge of a seller scanned in a store: the ones made by RMS and the blocked ones (before 1C is asked and after).
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Post("/sellers/check", handler.CheckSeller)
	// «Войти админом»: an administrator works in a store as a seller without a badge.
	router.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Post("/sellers/admin", handler.AdminSeller)
	// The last action of the seller chosen on a device of a store (the site, at most every 5 minutes).
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Post("/sellers/activity", handler.SellerActivity)
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/favorite_stores", handler.FavoriteStores)
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Put("/favorite_stores", handler.SetFavoriteStores)
	// Markdowns: a store sends batches and finishes them (any signed-in user of the store); a batch is approved
	// automatically (the markdown_approve job, see the package requestrule).
	// «АРМ товароведа»: the requests of the stores for approval (markdowns, returns, write-offs) — for the roles given the
	// application and the admins.
	router.Route("/goods_requests", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppMerchandiser))
		r.Get("/", handler.GoodsRequests)
		r.Put("/{id}/approve", handler.ApproveGoodsRequest)
		r.Put("/{id}/reject", handler.RejectGoodsRequest)
		r.Put("/{id}/check", handler.CheckGoodsRequest)
		r.Put("/{id}/revoke", handler.RevokeGoodsRequest)
		r.Put("/{id}/hold", handler.HoldGoodsRequest)
		r.Get("/search", handler.SearchGoodsRequests)
		r.Put("/settings", handler.SetGoodsRequestSettings)
		r.Get("/{id}/history", handler.GoodsRequestHistory)
		r.Get("/{id}/rule", handler.GoodsRequestRule)
		// The stores assigned to the managers of the department (shared by the users of the application).
		r.Get("/stores", handler.GoodsRequestStores)
		r.Put("/stores/{store}", handler.SetStoreMerchandiser)
		// The return requests of the stores as they go to 1C (read only).
		r.Get("/returns", handler.StoreReturns)
		r.Get("/returns/{id}", handler.StoreReturn)
	})
	// «АРМ товароведа» → «Сроки годности»: the shelf life and the rules of the products, the schemes of the markdown,
	// the classes of the shelf life and the store tasks «Контроль сроков годности».
	router.Route("/shelf_life", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppMerchandiser))
		r.Get("/", handler.ShelfLifeSetup)
		r.Put("/settings", handler.SetShelfLifeSettings)
		r.Post("/schemes", handler.SaveMarkdownScheme)
		r.Put("/schemes/{id}", handler.SaveMarkdownScheme)
		r.Delete("/schemes/{id}", handler.DeleteMarkdownScheme)
		r.Put("/groups/{id}", handler.SetShelfLifeRule(true))
		r.Put("/products/{id}", handler.SetShelfLifeRule(false))
		r.Put("/products", handler.SetShelfLifeRules)
		r.Get("/tasks", handler.ShelfLifeTasks)
	})
	// «АРМ товароведа» → «Правила и сроки»: the typical reasons of the requests, the rules of their automatic approval,
	// the variants of the discount and the switch of the approval by the rules.
	router.Route("/request_rules", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppMerchandiser))
		r.Get("/", handler.RequestRules)
		r.Put("/mode", handler.SetRequestRulesMode)
		r.Put("/discounts", handler.SetDiscountVariants)
		r.Post("/reasons", handler.SaveRequestReason)
		r.Put("/reasons/{id}", handler.SaveRequestReason)
		r.Delete("/reasons/{id}", handler.DeleteRequestReason)
		r.Post("/rules", handler.SaveRequestRule)
		r.Post("/rules/test", handler.TestRequestRule)
		r.Put("/rules/{id}", handler.SaveRequestRule)
		r.Delete("/rules/{id}", handler.DeleteRequestRule)
	})
	// «АРМ ценообразователя»: the prices of 1C by the pricing models and the stores — for the roles given the
	// application and the admins.
	router.Route("/pricing", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth), handler.AppAccess(models.AppPricing))
		r.Get("/models", handler.PriceModels)
		r.Put("/models/{price_type}", handler.SavePriceModel)
		r.Get("/stores", handler.PricingStores)
		r.Get("/prices", handler.PricingPrices)
		r.Get("/prices/{product}/history", handler.PriceHistory)
	})
	router.Route("/markdowns", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth))
		r.Get("/", handler.StoreMarkdownList)
		r.Post("/", handler.CreateMarkdown)
		r.Get("/product", handler.MarkdownProduct)
		r.Get("/reasons", handler.StoreRequestReasons)
		r.Put("/{id}/finish", handler.FinishMarkdown)
		r.Put("/{id}/withdraw", handler.WithdrawMarkdown)
		r.Post("/send", handler.SendMarkdowns)
		r.Put("/{id}/document", handler.SetMarkdownDocument)
		r.Post("/{id}/photos", handler.AddMarkdownPhoto)
		r.Get("/photos/{photo}", handler.MarkdownPhotoContent)
	})
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/prices", handler.Prices)
	router.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/stocks/{store_id}", handler.Stocks)

	router.Route("/return_request", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth))
		r.Get("/", handler.ReturnRequests)
		r.Post("/", handler.ReturnRequests)
		r.Get("/{id}", handler.ReturnRequests)
		r.Put("/{id}", handler.ReturnRequests)
		r.Get("/{id}/status", handler.GetReturnRequestStatus)
		r.Post("/{id}/status", handler.ReturnRequests)
	})
	router.Route("/files", func(r chi.Router) {
		r.Use(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth))
		r.Get("/", handler.Files)
		r.Get("/by-path", handler.FileByPath)
		r.Get("/{id}", handler.File)
		r.Get("/{id}/content", handler.FileContent)
		r.Post("/", handler.CreateFile)
		r.Put("/{id}", handler.UpdateFile)
		r.Delete("/{id}", handler.DeleteFile)
	})
	router.Route("/auth", func(r chi.Router) {
		r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/session", handler.Session)
		r.With(hdlr.OriginMiddleware(cfg.AppOrigins...)).Post("/login", handler.Login)
		r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Post("/logout", handler.Logout)
		r.With(hdlr.OriginMiddleware(cfg.AppOrigins...)).Post("/refresh", handler.RefreshToken)
		// One-time QR login: a signed-in user creates a code, a phone spends it to open its own session.
		r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Post("/login_code", handler.CreateLoginCode)
		r.With(hdlr.OriginMiddleware(cfg.AppOrigins...)).Post("/login_code/redeem", handler.LoginByCode)
	})

	router.Route("/users", func(r chi.Router) {
		r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/", handler.UserList)
		r.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Post("/", handler.CreateUser)
		r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/{id}", handler.UserByID)
		r.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Put("/{id}", handler.SaveUser)
		r.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Delete("/{id}", handler.DeleteUser)
		// The PIN of a user and a new token with a PIN — only for the administration.
		r.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Get("/{id}/pin", handler.UserPIN)
		r.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Post("/{id}/credentials", handler.RegenerateCredentials)
	})

	router.Route("/roles", func(r chi.Router) {
		r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/", handler.RoleList)
		r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/{id}", handler.RoleByID)
		r.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Post("/", handler.CreateRole)
		r.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Put("/{id}", handler.SaveRole)
		r.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Delete("/{id}", handler.DeleteRole)
	})
	router.Route("/positions", func(r chi.Router) {
		r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/", handler.PositionList)
		r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/{id}", handler.PositionByID)
		r.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Post("/", handler.CreatePosition)
		r.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Put("/{id}", handler.SavePosition)
		r.With(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth)).Delete("/{id}", handler.DeletePosition)
	})
	for _, kind := range []string{"task_types", "task_scheduling", "tasks", "task_status_history"} {
		router.Route("/"+kind, func(r chi.Router) {
			if kind == "tasks" {
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/current", handler.TaskCurrent)
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/types", handler.TaskTypesAvailable)
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Post("/manual", handler.TaskCreateManual)
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/{id}/stoppers", handler.StopperTask)
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Put("/{id}/stoppers/check", handler.SetStopperTaskCheck)
				// «Контроль сроков годности»: the positions and the dates the store finds.
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/{id}/shelf_life", handler.ShelfLifeTask)
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Put("/{id}/shelf_life/{product}", handler.SetShelfLifeItem)
				// «Печать ценников»: positions, tags added by hand, print marks and product search.
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/price_tags/product", handler.PriceTagProduct)
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Post("/price_tags/product", handler.AddPriceTagProduct)
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/{id}/price_tags", handler.PriceTagTask)
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Post("/{id}/price_tags", handler.AddPriceTag)
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Put("/{id}/price_tags/printed", handler.SetPriceTagsPrinted)
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Get("/{id}/price_tags/products", handler.PriceTagProducts)
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Put("/{id}/price_tags/{item}", handler.SetPriceTag)
				r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Delete("/{id}/price_tags/{item}", handler.DeletePriceTag)
				for _, action := range []string{"start", "cancel", "complete"} {
					r.With(hdlr.GetAuthMiddlewareFunc(tokenMaker, deps.Auth)).Post("/{id}/"+action, handler.TaskAction(action))
				}
			}
			r.Group(func(r chi.Router) {
				r.Use(hdlr.GetAdminMiddlewareFunc(tokenMaker, deps.Auth))
				if kind == "task_types" {
					r.Post("/{id}/generate", handler.TaskGenerateType)
				}
				r.Get("/", handler.TaskResource(kind))
				r.Get("/{id}", handler.TaskResource(kind))
				r.Post("/", handler.TaskResource(kind))
				r.Put("/{id}", handler.TaskResource(kind))
				r.Delete("/{id}", handler.TaskResource(kind))
			})
		})
	}
	address := fmt.Sprintf(":%d", cfg.Port)

	srv := &http.Server{
		Addr:         address,
		Handler:      router,
		ReadTimeout:  cfg.Timeout,
		WriteTimeout: cfg.Timeout,
		IdleTimeout:  cfg.IdleTimeout,
	}

	return &App{log: deps.Logger, hTTPServer: srv, address: address}
}

// Run runs HTTP server.
func (a *App) Run() error {
	const op = "httpapp.Run"

	a.log.Info("starting server", slog.String("address", a.address))

	l, err := net.Listen("tcp", a.address)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}

	a.log.Info("HTTP server started", slog.String("addr", l.Addr().String()))

	if err := a.hTTPServer.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("%s: %w", op, err)
	}

	return nil
}

// Stop stops HTTP server.
func (a *App) Stop() error {
	const op = "httpapp.Stop"

	a.log.With(slog.String("op", op)).
		Info("stopping HTTP server", slog.String("port", a.address))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := a.hTTPServer.Shutdown(ctx); err != nil {
		return fmt.Errorf("%s: %w", op, errors.Join(err, a.hTTPServer.Close()))
	}
	return nil
}

func initMiddlewares(router chi.Router, log *slog.Logger) {
	router.Use(middleware.RequestID)
	router.Use(middleware.ClientIPFromRemoteAddr)
	router.Use(mwLogger.New(log))
	router.Use(middleware.Recoverer)
	router.Use(middleware.URLFormat)
}
