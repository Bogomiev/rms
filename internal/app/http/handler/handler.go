package handler

import (
	"context"
	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/token"
	"time"
)

type AuthService interface {
	SessionValidator
	Login(context.Context, string, string) (string, string, string, *models.User, error)
	Logout(context.Context, string) error
	RefreshToken(context.Context, string) (string, string, string, error)
}

type UserService interface {
	UserManagementService
	RegisterNewUser(context.Context, string, string, string, bool) (int64, error)
	UserTokenValid(context.Context, string) (bool, error)
	StoreSelectionSettings(context.Context, string) (models.StoreSelectionSettings, error)
	UserList(context.Context, models.UserPage) ([]*models.User, error)
}

type TokenVerifier interface {
	VerifyToken(string) (*token.UserClaims, error)
}

type Handler struct {
	returns         ReturnRequestService
	tasks           TaskService
	taskTimezone    *time.Location
	roles           RoleService
	positions       PositionService
	files           FileService
	discounts       DiscountService
	stoppers        StopperService
	storageGroups   StorageGroupService
	equipmentTypes  EquipmentTypeService
	equipmentModels EquipmentModelService
	storeEquipment  StoreEquipmentService
	markdowns       MarkdownService
	salesPlans      SalesPlanService
	territory       TerritoryService
	priceTags       PriceTagService
	prices          PriceService
	stocks          StockService
	marketplace     MarketplaceService
	productInfo     ProductInfoService
	tokens          TokenVerifier
	authService     AuthService
	userService     UserService
	productService  ProductService
	storeService    StoreService
	accessTTL       time.Duration
	refreshTTL      time.Duration
}

func NewHandler(auth AuthService, user UserService) *Handler {
	return &Handler{authService: auth, userService: user, accessTTL: 15 * time.Minute, refreshTTL: 2160 * time.Hour}
}

type ProductService interface {
	SearchProducts(context.Context, models.ProductFilter) ([]models.Product, error)
}
type StoreService interface {
	Stores(context.Context) (models.StoresResponse, error)
	UpdateStoreSalePointTag(context.Context, uuid.UUID, string) (*models.Store, error)
}

func (h *Handler) Configure(products ProductService, stores StoreService, accessTTL, refreshTTL time.Duration) {
	h.productService = products
	h.storeService = stores
	if accessTTL > 0 {
		h.accessTTL = accessTTL
	}
	if refreshTTL > 0 {
		h.refreshTTL = refreshTTL
	}
}
