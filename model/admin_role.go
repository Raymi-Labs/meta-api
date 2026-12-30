package model

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"gorm.io/gorm"
)

const (
	adminRBACLegacyBackfillOptionKey     = "AdminRBACLegacyBackfilled"
	adminRBACChannelOpsOwnScopeOptionKey = "AdminRBACChannelOpsOwnScopeMigrated"
	adminRBACRedisVersionKey             = "admin_rbac:ver"
	adminRBACRedisUserKeyPrefix          = "admin_rbac:u:"
	adminRBACCacheTTL                    = 60 * time.Second
)

var adminRoleCodePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

type AdminRole struct {
	Id          int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Code        string `json:"code" gorm:"type:varchar(64);uniqueIndex;not null"`
	Name        string `json:"name" gorm:"type:varchar(64);uniqueIndex;not null"`
	Description string `json:"description" gorm:"type:varchar(255);not null;default:''"`
	Permissions string `json:"-" gorm:"type:text;not null"`
	IsSystem    bool   `json:"is_system" gorm:"not null;default:false"`
	Enabled     bool   `json:"enabled" gorm:"not null;default:true;index"`
	CreatedAt   int64  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt   int64  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (AdminRole) TableName() string {
	return "admin_roles"
}

type UserAdminRole struct {
	Id         int   `json:"id" gorm:"primaryKey;autoIncrement"`
	UserId     int   `json:"user_id" gorm:"not null;uniqueIndex:idx_user_admin_role;index"`
	RoleId     int   `json:"role_id" gorm:"not null;uniqueIndex:idx_user_admin_role;index"`
	AssignedBy int   `json:"assigned_by" gorm:"not null;default:0"`
	CreatedAt  int64 `json:"created_at" gorm:"autoCreateTime"`
}

func (UserAdminRole) TableName() string {
	return "user_admin_roles"
}

type AdminRoleSummary struct {
	Id      int    `json:"id"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

type AdminRoleView struct {
	Id          int      `json:"id"`
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	IsSystem    bool     `json:"is_system"`
	Enabled     bool     `json:"enabled"`
	MemberCount int64    `json:"member_count"`
	CreatedAt   int64    `json:"created_at"`
	UpdatedAt   int64    `json:"updated_at"`
}

type AdminRoleMemberView struct {
	UserId      int    `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Status      int    `json:"status"`
	AssignedBy  int    `json:"assigned_by"`
	CreatedAt   int64  `json:"created_at"`
}

type ResolvedAdminAccess struct {
	UserId         int                 `json:"user_id"`
	LiveRole       int                 `json:"live_role"`
	LiveStatus     int                 `json:"live_status"`
	IsRoot         bool                `json:"is_root"`
	IsActive       bool                `json:"is_active"`
	Roles          []AdminRoleSummary  `json:"roles"`
	PermissionList []string            `json:"permissions"`
	Permissions    map[string]struct{} `json:"-"`
}

func (a *ResolvedAdminAccess) HasPermission(perm string) bool {
	if a == nil || !a.IsActive {
		return false
	}
	if a.IsRoot {
		return true
	}
	_, ok := a.Permissions[perm]
	return ok
}

func (a *ResolvedAdminAccess) HasAnyPermission(perms ...string) bool {
	if a == nil || !a.IsActive {
		return false
	}
	if a.IsRoot {
		return true
	}
	for _, perm := range perms {
		if _, ok := a.Permissions[perm]; ok {
			return true
		}
	}
	return false
}

func (a *ResolvedAdminAccess) HasAnyAdminAccess() bool {
	if a == nil || !a.IsActive {
		return false
	}
	return a.IsRoot || len(a.Permissions) > 0
}

type cachedAdminAccessPayload struct {
	Ver            string             `json:"ver"`
	UserId         int                `json:"user_id"`
	LiveRole       int                `json:"live_role"`
	LiveStatus     int                `json:"live_status"`
	IsRoot         bool               `json:"is_root"`
	IsActive       bool               `json:"is_active"`
	Roles          []AdminRoleSummary `json:"roles"`
	PermissionList []string           `json:"permissions"`
}

type localAdminAccessEntry struct {
	access    *ResolvedAdminAccess
	expiresAt time.Time
}

// adminRBACNegativeTableTTL bounds how long a "tables missing" probe is trusted,
// so replicas that start before the master finishes migrating re-check instead
// of falling back to legacy role checks forever.
const adminRBACNegativeTableTTL = 30 * time.Second

var adminRBACCache = struct {
	mu              sync.RWMutex
	db              *gorm.DB
	tablesKnown     bool
	tablesReady     bool
	tablesCheckedAt time.Time
	version         uint64
	entries         map[int]localAdminAccessEntry
}{
	entries: make(map[int]localAdminAccessEntry),
}

// ResetAdminRBACCache clears in-process RBAC cache (used by tests and migrations).
func ResetAdminRBACCache() {
	adminRBACCache.mu.Lock()
	defer adminRBACCache.mu.Unlock()
	adminRBACCache.db = nil
	adminRBACCache.tablesKnown = false
	adminRBACCache.tablesReady = false
	adminRBACCache.version++
	adminRBACCache.entries = make(map[int]localAdminAccessEntry)
}

func HasAdminRBACTables() bool {
	return hasAdminRBACTables(DB)
}

func hasAdminRBACTables(q *gorm.DB) bool {
	if q == nil {
		return false
	}
	rootDB := DB
	adminRBACCache.mu.RLock()
	if rootDB != nil && adminRBACCache.db == rootDB && adminRBACCache.tablesKnown &&
		(adminRBACCache.tablesReady || time.Since(adminRBACCache.tablesCheckedAt) < adminRBACNegativeTableTTL) {
		ready := adminRBACCache.tablesReady
		adminRBACCache.mu.RUnlock()
		return ready
	}
	adminRBACCache.mu.RUnlock()

	// Always run Migrator.HasTable on q (which may be an active tx) to avoid
	// deadlocking single-connection SQLite pools when called inside a transaction.
	ready := q.Migrator().HasTable(&AdminRole{}) && q.Migrator().HasTable(&UserAdminRole{})

	adminRBACCache.mu.Lock()
	defer adminRBACCache.mu.Unlock()
	if rootDB != nil && adminRBACCache.db != rootDB {
		adminRBACCache.db = rootDB
		adminRBACCache.entries = make(map[int]localAdminAccessEntry)
		adminRBACCache.version++
	}
	if rootDB != nil {
		if ready && !adminRBACCache.tablesReady {
			// Tables just appeared (e.g. master finished migrating): drop any
			// legacy-fallback results computed while they were missing.
			adminRBACCache.version++
			adminRBACCache.entries = make(map[int]localAdminAccessEntry)
		}
		adminRBACCache.tablesKnown = true
		adminRBACCache.tablesReady = ready
		adminRBACCache.tablesCheckedAt = time.Now()
	}
	return ready
}

func InvalidateUserAdminAccess(userID int) {
	if userID <= 0 {
		return
	}
	adminRBACCache.mu.Lock()
	delete(adminRBACCache.entries, userID)
	// Bump the version so an in-flight load that read the DB before this
	// change cannot write its stale result back into the cache.
	adminRBACCache.version++
	adminRBACCache.mu.Unlock()

	if common.RedisEnabled && common.RDB != nil {
		_ = common.RedisDelKey(fmt.Sprintf("%s%d", adminRBACRedisUserKeyPrefix, userID))
	}
}

func InvalidateAllAdminAccess() {
	adminRBACCache.mu.Lock()
	adminRBACCache.version++
	adminRBACCache.entries = make(map[int]localAdminAccessEntry)
	adminRBACCache.mu.Unlock()

	if common.RedisEnabled && common.RDB != nil {
		_ = common.RedisSet(adminRBACRedisVersionKey, strconv.FormatInt(time.Now().UnixNano(), 10), 0)
	}
}

func parseRolePermissionsJSON(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var list []string
	if err := common.Unmarshal([]byte(raw), &list); err != nil {
		return []string{}
	}
	valid := make([]string, 0, len(list))
	seen := make(map[string]struct{}, len(list))
	for _, code := range list {
		trimmed := strings.TrimSpace(code)
		if !constant.IsValidAdminPermission(trimmed) {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		valid = append(valid, trimmed)
	}
	sort.Strings(valid)
	return valid
}

func encodeRolePermissionsJSON(perms []string) (string, error) {
	if perms == nil {
		perms = []string{}
	}
	raw, err := common.Marshal(perms)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func buildPermissionSet(perms []string) map[string]struct{} {
	set := make(map[string]struct{}, len(perms))
	for _, perm := range perms {
		set[perm] = struct{}{}
	}
	return set
}

func cloneResolvedAdminAccess(src *ResolvedAdminAccess) *ResolvedAdminAccess {
	if src == nil {
		return nil
	}
	cp := &ResolvedAdminAccess{
		UserId:         src.UserId,
		LiveRole:       src.LiveRole,
		LiveStatus:     src.LiveStatus,
		IsRoot:         src.IsRoot,
		IsActive:       src.IsActive,
		Roles:          make([]AdminRoleSummary, len(src.Roles)),
		PermissionList: make([]string, len(src.PermissionList)),
	}
	copy(cp.Roles, src.Roles)
	copy(cp.PermissionList, src.PermissionList)
	cp.Permissions = buildPermissionSet(cp.PermissionList)
	return cp
}

// MigrateAdminRBAC creates admin RBAC tables, idempotently seeds preset roles,
// and performs a one-time backfill binding pre-existing RoleAdminUser accounts
// to the legacy_admin role so existing administrators keep uninterrupted access.
func MigrateAdminRBAC(db *gorm.DB) error {
	if db == nil {
		return errors.New("db is nil")
	}
	if err := db.AutoMigrate(&AdminRole{}, &UserAdminRole{}); err != nil {
		return err
	}
	if err := seedAdminRolesTx(db); err != nil {
		return err
	}
	if err := migrateChannelOpsOwnScopeOnce(db); err != nil {
		return err
	}
	if err := backfillLegacyAdminsOnce(db); err != nil {
		return err
	}
	ResetAdminRBACCache()
	return nil
}

// migrateChannelOpsOwnScopeOnce upgrades an unmodified built-in channel_ops role
// seeded prior to own-channel permission scoping so existing channel_ops accounts
// automatically inherit own-only visibility without overwriting Root customizations.
func migrateChannelOpsOwnScopeOnce(db *gorm.DB) error {
	hasOptionsTable := db.Migrator().HasTable(&Option{})
	if hasOptionsTable {
		var opt Option
		err := db.Where(&Option{Key: adminRBACChannelOpsOwnScopeOptionKey}).First(&opt).Error
		if err == nil && opt.Value == "1" {
			return nil
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}

	var role AdminRole
	err := db.Where("code = ?", constant.AdminRoleCodeChannelOps).First(&role).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if hasOptionsTable {
				return db.Save(&Option{Key: adminRBACChannelOpsOwnScopeOptionKey, Value: "1"}).Error
			}
			return nil
		}
		return err
	}

	currentPerms := parseRolePermissionsJSON(role.Permissions)
	legacyPerms, normErr := constant.NormalizeAdminPermissions(constant.LegacyChannelOpsTemplatePermissions())
	if normErr != nil {
		return normErr
	}

	if role.IsSystem && slices.Equal(currentPerms, legacyPerms) {
		var newTpl *constant.AdminRoleTemplate
		for _, tpl := range constant.GetAdminRoleTemplates() {
			if tpl.Code == constant.AdminRoleCodeChannelOps {
				cp := tpl
				newTpl = &cp
				break
			}
		}
		if newTpl != nil {
			normalized, err := constant.NormalizeAdminPermissions(newTpl.Permissions)
			if err != nil {
				return err
			}
			encoded, err := encodeRolePermissionsJSON(normalized)
			if err != nil {
				return err
			}
			updates := map[string]any{"permissions": encoded}
			if role.Description == "负责渠道、模型与智能路由观测排查，支持测试与指定渠道调试" {
				updates["description"] = newTpl.Description
			}
			if err := db.Model(&AdminRole{}).Where("id = ? AND permissions = ?", role.Id, role.Permissions).Updates(updates).Error; err != nil {
				return err
			}
			InvalidateAllAdminAccess()
		}
	}

	if hasOptionsTable {
		if err := db.Save(&Option{Key: adminRBACChannelOpsOwnScopeOptionKey, Value: "1"}).Error; err != nil {
			return err
		}
	}
	return nil
}

func seedAdminRolesTx(db *gorm.DB) error {
	templates := constant.GetAdminRoleTemplates()
	for _, tpl := range templates {
		var existing AdminRole
		err := db.Where("code = ?", tpl.Code).First(&existing).Error
		if err == nil {
			continue
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		normalized, normErr := constant.NormalizeAdminPermissions(tpl.Permissions)
		if normErr != nil {
			return normErr
		}
		encoded, encErr := encodeRolePermissionsJSON(normalized)
		if encErr != nil {
			return encErr
		}
		role := AdminRole{
			Code:        tpl.Code,
			Name:        tpl.Name,
			Description: tpl.Description,
			Permissions: encoded,
			IsSystem:    tpl.IsSystem,
			Enabled:     true,
		}
		if err := db.Create(&role).Error; err != nil {
			// Guard against a concurrent seed race or a Root-created custom role
			// that already uses this template's name. A missing optional template
			// must never block startup; only legacy_admin is required below.
			var recheck AdminRole
			if checkErr := db.Where("code = ?", tpl.Code).First(&recheck).Error; checkErr == nil {
				continue
			}
			if tpl.Code == constant.AdminRoleCodeLegacyAdmin {
				return err
			}
			common.SysLog(fmt.Sprintf("skip seeding admin role template %s: %v", tpl.Code, err))
		}
	}
	return nil
}

func backfillLegacyAdminsOnce(db *gorm.DB) error {
	if !db.Migrator().HasTable(&User{}) {
		return nil
	}
	hasOptionsTable := db.Migrator().HasTable(&Option{})
	if hasOptionsTable {
		var opt Option
		// Struct conditions let GORM quote the reserved `key` column per dialect.
		err := db.Where(&Option{Key: adminRBACLegacyBackfillOptionKey}).First(&opt).Error
		if err == nil && opt.Value == "1" {
			return nil
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}

	var legacyRole AdminRole
	if err := db.Where("code = ?", constant.AdminRoleCodeLegacyAdmin).First(&legacyRole).Error; err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var admins []User
		if err := tx.Select("id").Where("role = ?", common.RoleAdminUser).Find(&admins).Error; err != nil {
			return err
		}
		for _, admin := range admins {
			var count int64
			if err := tx.Model(&UserAdminRole{}).Where("user_id = ?", admin.Id).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				continue
			}
			binding := UserAdminRole{
				UserId:     admin.Id,
				RoleId:     legacyRole.Id,
				AssignedBy: 0,
			}
			if err := tx.Create(&binding).Error; err != nil {
				return err
			}
		}
		if hasOptionsTable {
			opt := Option{Key: adminRBACLegacyBackfillOptionKey, Value: "1"}
			if err := tx.Save(&opt).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func getRedisAdminRBACVersion() string {
	if !common.RedisEnabled || common.RDB == nil {
		return ""
	}
	ver, err := common.RedisGet(adminRBACRedisVersionKey)
	if err != nil {
		return "0"
	}
	if ver == "" {
		return "0"
	}
	return ver
}

// ResolveUserAdminAccess returns the effective admin access for userID.
// When RBAC tables exist (all production environments and RBAC tests), it verifies
// live user status & role and enforces strict deny-by-default role permission unions.
// When RBAC tables do not exist (legacy isolated tests), it falls back to fallbackRole.
func ResolveUserAdminAccess(userID int, fallbackRole int) (*ResolvedAdminAccess, error) {
	if userID <= 0 {
		return &ResolvedAdminAccess{
			UserId:         userID,
			LiveRole:       common.RoleGuestUser,
			LiveStatus:     common.UserStatusDisabled,
			IsActive:       false,
			Roles:          []AdminRoleSummary{},
			PermissionList: []string{},
			Permissions:    map[string]struct{}{},
		}, nil
	}

	db := DB
	if db == nil || !hasAdminRBACTables(db) {
		return resolveLegacyFallbackAccess(userID, fallbackRole), nil
	}

	// Check Redis cache first in multi-node deployments so role/user invalidations
	// propagate immediately across replicas.
	if common.RedisEnabled && common.RDB != nil {
		ver := getRedisAdminRBACVersion()
		if raw, err := common.RedisGet(fmt.Sprintf("%s%d", adminRBACRedisUserKeyPrefix, userID)); err == nil && raw != "" {
			var payload cachedAdminAccessPayload
			if uErr := common.Unmarshal([]byte(raw), &payload); uErr == nil && payload.Ver == ver && payload.UserId == userID {
				return &ResolvedAdminAccess{
					UserId:         payload.UserId,
					LiveRole:       payload.LiveRole,
					LiveStatus:     payload.LiveStatus,
					IsRoot:         payload.IsRoot,
					IsActive:       payload.IsActive,
					Roles:          payload.Roles,
					PermissionList: payload.PermissionList,
					Permissions:    buildPermissionSet(payload.PermissionList),
				}, nil
			}
		}
		access, err := loadUserAdminAccessFromDB(db, userID)
		if err != nil {
			return nil, err
		}
		payload := cachedAdminAccessPayload{
			Ver:            ver,
			UserId:         access.UserId,
			LiveRole:       access.LiveRole,
			LiveStatus:     access.LiveStatus,
			IsRoot:         access.IsRoot,
			IsActive:       access.IsActive,
			Roles:          access.Roles,
			PermissionList: access.PermissionList,
		}
		if encoded, mErr := common.Marshal(payload); mErr == nil {
			_ = common.RedisSet(fmt.Sprintf("%s%d", adminRBACRedisUserKeyPrefix, userID), string(encoded), adminRBACCacheTTL)
		}
		return access, nil
	}

	// Single-node / non-Redis in-process cache keyed by DB pointer and version.
	now := time.Now()
	adminRBACCache.mu.RLock()
	if adminRBACCache.db == db {
		if entry, ok := adminRBACCache.entries[userID]; ok && now.Before(entry.expiresAt) {
			cached := cloneResolvedAdminAccess(entry.access)
			adminRBACCache.mu.RUnlock()
			return cached, nil
		}
	}
	startVer := adminRBACCache.version
	adminRBACCache.mu.RUnlock()

	access, err := loadUserAdminAccessFromDB(db, userID)
	if err != nil {
		return nil, err
	}

	adminRBACCache.mu.Lock()
	if adminRBACCache.db == db && adminRBACCache.version == startVer {
		adminRBACCache.entries[userID] = localAdminAccessEntry{
			access:    cloneResolvedAdminAccess(access),
			expiresAt: time.Now().Add(adminRBACCacheTTL),
		}
	}
	adminRBACCache.mu.Unlock()

	return access, nil
}

func resolveLegacyFallbackAccess(userID int, role int) *ResolvedAdminAccess {
	if role >= common.RoleRootUser {
		all := constant.AllAdminPermissionCodes()
		return &ResolvedAdminAccess{
			UserId:         userID,
			LiveRole:       role,
			LiveStatus:     common.UserStatusEnabled,
			IsRoot:         true,
			IsActive:       true,
			Roles:          []AdminRoleSummary{},
			PermissionList: all,
			Permissions:    buildPermissionSet(all),
		}
	}
	if role >= common.RoleAdminUser {
		perms := constant.LegacyAdminDefaultPermissionCodes()
		return &ResolvedAdminAccess{
			UserId:         userID,
			LiveRole:       role,
			LiveStatus:     common.UserStatusEnabled,
			IsRoot:         false,
			IsActive:       true,
			Roles:          []AdminRoleSummary{},
			PermissionList: perms,
			Permissions:    buildPermissionSet(perms),
		}
	}
	return &ResolvedAdminAccess{
		UserId:         userID,
		LiveRole:       role,
		LiveStatus:     common.UserStatusEnabled,
		IsRoot:         false,
		IsActive:       true,
		Roles:          []AdminRoleSummary{},
		PermissionList: []string{},
		Permissions:    map[string]struct{}{},
	}
}

func loadUserAdminAccessFromDB(db *gorm.DB, userID int) (*ResolvedAdminAccess, error) {
	var user User
	err := db.Select("id", "role", "status").Where("id = ?", userID).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &ResolvedAdminAccess{
			UserId:         userID,
			LiveRole:       common.RoleGuestUser,
			LiveStatus:     common.UserStatusDisabled,
			IsActive:       false,
			Roles:          []AdminRoleSummary{},
			PermissionList: []string{},
			Permissions:    map[string]struct{}{},
		}, nil
	}
	if err != nil {
		return nil, err
	}

	if user.Status != common.UserStatusEnabled {
		return &ResolvedAdminAccess{
			UserId:         userID,
			LiveRole:       user.Role,
			LiveStatus:     user.Status,
			IsActive:       false,
			Roles:          []AdminRoleSummary{},
			PermissionList: []string{},
			Permissions:    map[string]struct{}{},
		}, nil
	}

	if user.Role >= common.RoleRootUser {
		all := constant.AllAdminPermissionCodes()
		return &ResolvedAdminAccess{
			UserId:         userID,
			LiveRole:       user.Role,
			LiveStatus:     user.Status,
			IsRoot:         true,
			IsActive:       true,
			Roles:          []AdminRoleSummary{},
			PermissionList: all,
			Permissions:    buildPermissionSet(all),
		}, nil
	}

	if user.Role < common.RoleAdminUser {
		return &ResolvedAdminAccess{
			UserId:         userID,
			LiveRole:       user.Role,
			LiveStatus:     user.Status,
			IsRoot:         false,
			IsActive:       true,
			Roles:          []AdminRoleSummary{},
			PermissionList: []string{},
			Permissions:    map[string]struct{}{},
		}, nil
	}

	var roles []AdminRole
	err = db.Table("admin_roles").
		Joins("INNER JOIN user_admin_roles ON user_admin_roles.role_id = admin_roles.id").
		Where("user_admin_roles.user_id = ?", userID).
		Order("admin_roles.id ASC").
		Find(&roles).Error
	if err != nil {
		return nil, err
	}

	summaries := make([]AdminRoleSummary, 0, len(roles))
	permSet := make(map[string]struct{})
	for _, role := range roles {
		summaries = append(summaries, AdminRoleSummary{
			Id:      role.Id,
			Code:    role.Code,
			Name:    role.Name,
			Enabled: role.Enabled,
		})
		if !role.Enabled {
			continue
		}
		for _, perm := range parseRolePermissionsJSON(role.Permissions) {
			permSet[perm] = struct{}{}
		}
	}
	permList := make([]string, 0, len(permSet))
	for perm := range permSet {
		permList = append(permList, perm)
	}
	sort.Strings(permList)

	return &ResolvedAdminAccess{
		UserId:         userID,
		LiveRole:       user.Role,
		LiveStatus:     user.Status,
		IsRoot:         false,
		IsActive:       true,
		Roles:          summaries,
		PermissionList: permList,
		Permissions:    permSet,
	}, nil
}

// UserHasAdminPermission checks whether userID holds the specific admin permission.
// Used by relay, model visibility, and background services outside gin middleware.
func UserHasAdminPermission(userID int, perm string) bool {
	if userID <= 0 {
		return false
	}
	fallbackRole := common.RoleCommonUser
	if !HasAdminRBACTables() {
		if userCache, err := GetUserCache(userID); err == nil && userCache != nil {
			if userCache.Status != common.UserStatusEnabled {
				return false
			}
			fallbackRole = userCache.Role
		} else if user, uErr := GetUserById(userID, false); uErr == nil && user != nil {
			if user.Status != common.UserStatusEnabled {
				return false
			}
			fallbackRole = user.Role
		}
	}
	access, err := ResolveUserAdminAccess(userID, fallbackRole)
	if err != nil || access == nil {
		return false
	}
	return access.HasPermission(perm)
}

func UserHasAnyAdminPermission(userID int, perms ...string) bool {
	if userID <= 0 {
		return false
	}
	fallbackRole := common.RoleCommonUser
	if !HasAdminRBACTables() {
		if userCache, err := GetUserCache(userID); err == nil && userCache != nil {
			if userCache.Status != common.UserStatusEnabled {
				return false
			}
			fallbackRole = userCache.Role
		} else if user, uErr := GetUserById(userID, false); uErr == nil && user != nil {
			if user.Status != common.UserStatusEnabled {
				return false
			}
			fallbackRole = user.Role
		}
	}
	access, err := ResolveUserAdminAccess(userID, fallbackRole)
	if err != nil || access == nil {
		return false
	}
	return access.HasAnyPermission(perms...)
}

func toAdminRoleView(role *AdminRole, memberCount int64) AdminRoleView {
	return AdminRoleView{
		Id:          role.Id,
		Code:        role.Code,
		Name:        role.Name,
		Description: role.Description,
		Permissions: parseRolePermissionsJSON(role.Permissions),
		IsSystem:    role.IsSystem,
		Enabled:     role.Enabled,
		MemberCount: memberCount,
		CreatedAt:   role.CreatedAt,
		UpdatedAt:   role.UpdatedAt,
	}
}

func ListAdminRoles() ([]AdminRoleView, error) {
	var roles []AdminRole
	if err := DB.Order("is_system DESC, id ASC").Find(&roles).Error; err != nil {
		return nil, err
	}
	type countRow struct {
		RoleId int
		Total  int64
	}
	var counts []countRow
	if err := DB.Table("user_admin_roles").
		Select("user_admin_roles.role_id AS role_id, COUNT(*) AS total").
		Joins("INNER JOIN users ON users.id = user_admin_roles.user_id AND users.deleted_at IS NULL").
		Group("user_admin_roles.role_id").
		Scan(&counts).Error; err != nil {
		return nil, err
	}
	countMap := make(map[int]int64, len(counts))
	for _, row := range counts {
		countMap[row.RoleId] = row.Total
	}
	result := make([]AdminRoleView, 0, len(roles))
	for i := range roles {
		result = append(result, toAdminRoleView(&roles[i], countMap[roles[i].Id]))
	}
	return result, nil
}

func GetAdminRoleByID(id int) (*AdminRoleView, error) {
	if id <= 0 {
		return nil, errors.New("角色 ID 无效")
	}
	var role AdminRole
	if err := DB.Where("id = ?", id).First(&role).Error; err != nil {
		return nil, err
	}
	var count int64
	if err := DB.Table("user_admin_roles").
		Joins("INNER JOIN users ON users.id = user_admin_roles.user_id AND users.deleted_at IS NULL").
		Where("user_admin_roles.role_id = ?", id).
		Count(&count).Error; err != nil {
		return nil, err
	}
	view := toAdminRoleView(&role, count)
	return &view, nil
}

func validateAdminRoleFields(name, code, description string) (string, string, string, error) {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	code = strings.TrimSpace(code)
	if name == "" {
		return "", "", "", errors.New("角色名称不能为空")
	}
	if len([]rune(name)) > 64 {
		return "", "", "", errors.New("角色名称不能超过 64 个字符")
	}
	if len([]rune(description)) > 255 {
		return "", "", "", errors.New("角色说明不能超过 255 个字符")
	}
	if code == "" {
		uuid := common.GetUUID()
		if len(uuid) > 12 {
			uuid = uuid[:12]
		}
		code = "custom_" + uuid
	}
	if !adminRoleCodePattern.MatchString(code) {
		return "", "", "", errors.New("角色标识仅支持字母、数字、下划线和短横线，长度不超过 64")
	}
	return name, code, description, nil
}

func CreateAdminRole(name, code, description string, permissions []string, enabled bool) (*AdminRoleView, error) {
	cleanName, cleanCode, cleanDesc, err := validateAdminRoleFields(name, code, description)
	if err != nil {
		return nil, err
	}
	normalized, err := constant.NormalizeAdminPermissions(permissions)
	if err != nil {
		return nil, err
	}
	encoded, err := encodeRolePermissionsJSON(normalized)
	if err != nil {
		return nil, err
	}
	var dup int64
	if err := DB.Model(&AdminRole{}).Where("name = ? OR code = ?", cleanName, cleanCode).Count(&dup).Error; err != nil {
		return nil, err
	}
	if dup > 0 {
		return nil, errors.New("角色名称或标识已存在")
	}
	role := AdminRole{
		Code:        cleanCode,
		Name:        cleanName,
		Description: cleanDesc,
		Permissions: encoded,
		IsSystem:    false,
		Enabled:     enabled,
	}
	if err := DB.Create(&role).Error; err != nil {
		return nil, err
	}
	InvalidateAllAdminAccess()
	view := toAdminRoleView(&role, 0)
	return &view, nil
}

func UpdateAdminRole(id int, name, description string, permissions []string, enabled *bool) (*AdminRoleView, error) {
	if id <= 0 {
		return nil, errors.New("角色 ID 无效")
	}
	var role AdminRole
	if err := DB.Where("id = ?", id).First(&role).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("角色不存在")
		}
		return nil, err
	}
	cleanName, _, cleanDesc, err := validateAdminRoleFields(name, role.Code, description)
	if err != nil {
		return nil, err
	}
	normalized, err := constant.NormalizeAdminPermissions(permissions)
	if err != nil {
		return nil, err
	}
	encoded, err := encodeRolePermissionsJSON(normalized)
	if err != nil {
		return nil, err
	}
	var dup int64
	if err := DB.Model(&AdminRole{}).Where("name = ? AND id <> ?", cleanName, id).Count(&dup).Error; err != nil {
		return nil, err
	}
	if dup > 0 {
		return nil, errors.New("角色名称已存在")
	}

	updates := map[string]any{
		"name":        cleanName,
		"description": cleanDesc,
		"permissions": encoded,
		"updated_at":  time.Now().Unix(),
	}
	if enabled != nil {
		updates["enabled"] = *enabled
	}
	if err := DB.Model(&AdminRole{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, err
	}
	InvalidateAllAdminAccess()
	return GetAdminRoleByID(id)
}

func DeleteAdminRole(id int) error {
	if id <= 0 {
		return errors.New("角色 ID 无效")
	}
	var role AdminRole
	if err := DB.Where("id = ?", id).First(&role).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("角色不存在")
		}
		return err
	}
	if role.IsSystem {
		return errors.New("内置系统角色不可删除，可选择停用")
	}
	var activeMembers int64
	if err := DB.Table("user_admin_roles").
		Joins("INNER JOIN users ON users.id = user_admin_roles.user_id AND users.deleted_at IS NULL").
		Where("user_admin_roles.role_id = ?", id).
		Count(&activeMembers).Error; err != nil {
		return err
	}
	if activeMembers > 0 {
		return fmt.Errorf("该角色下仍有 %d 名成员，请先移除成员后再删除", activeMembers)
	}
	if err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("role_id = ?", id).Delete(&UserAdminRole{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&AdminRole{}).Error
	}); err != nil {
		return err
	}
	InvalidateAllAdminAccess()
	return nil
}

func ListAdminRoleMembers(roleID int) ([]AdminRoleMemberView, error) {
	if roleID <= 0 {
		return nil, errors.New("角色 ID 无效")
	}
	var role AdminRole
	if err := DB.Where("id = ?", roleID).First(&role).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("角色不存在")
		}
		return nil, err
	}
	var rows []AdminRoleMemberView
	err := DB.Table("user_admin_roles").
		Select("users.id AS user_id, users.username AS username, users.display_name AS display_name, users.email AS email, users.status AS status, user_admin_roles.assigned_by AS assigned_by, user_admin_roles.created_at AS created_at").
		Joins("INNER JOIN users ON users.id = user_admin_roles.user_id AND users.deleted_at IS NULL").
		Where("user_admin_roles.role_id = ?", roleID).
		Order("user_admin_roles.id DESC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []AdminRoleMemberView{}
	}
	return rows, nil
}

func RemoveUserFromAdminRole(roleID, targetUserID, actorID int, actorUsername string) error {
	if roleID <= 0 || targetUserID <= 0 {
		return errors.New("参数无效")
	}
	var role AdminRole
	if err := DB.Where("id = ?", roleID).First(&role).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("角色不存在")
		}
		return err
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Select("id", "role", "username").Where("id = ?", targetUserID).First(&user).Error; err != nil {
			return err
		}
		if user.Role == common.RoleRootUser {
			return errors.New("不能修改超级管理员的角色")
		}
		if err := tx.Where("role_id = ? AND user_id = ?", roleID, targetUserID).Delete(&UserAdminRole{}).Error; err != nil {
			return err
		}
		var remaining int64
		if err := tx.Model(&UserAdminRole{}).Where("user_id = ?", targetUserID).Count(&remaining).Error; err != nil {
			return err
		}
		if remaining == 0 && user.Role == common.RoleAdminUser {
			if err := tx.Model(&User{}).Where("id = ?", targetUserID).Update("role", common.RoleCommonUser).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	_ = InvalidateUserAndTokenCaches(targetUserID)
	InvalidateUserAdminAccess(targetUserID)
	// Role membership changes are security-sensitive: bump the shared version so
	// a concurrent request on another node cannot re-cache pre-change permissions.
	InvalidateAllAdminAccess()
	RecordLogWithAdminInfo(targetUserID, LogTypeManage,
		fmt.Sprintf("超级管理员将用户移出后台角色「%s」", role.Name),
		map[string]any{
			"admin_id":       actorID,
			"admin_username": actorUsername,
			"role_id":        role.Id,
			"role_code":      role.Code,
		},
	)
	return nil
}

// SetUserAdminRoles replaces the assigned admin roles for targetUserID and keeps
// users.role synchronized (RoleAdminUser when >=1 role, RoleCommonUser when 0).
func SetUserAdminRoles(targetUserID int, roleIDs []int, actorID int, actorUsername string) ([]AdminRoleSummary, int, error) {
	if targetUserID <= 0 {
		return nil, 0, errors.New("用户 ID 无效")
	}
	uniqueIDs := make([]int, 0, len(roleIDs))
	seen := make(map[int]struct{}, len(roleIDs))
	for _, id := range roleIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}
	sort.Ints(uniqueIDs)

	var assignedRoles []AdminRole
	var prevRoleNames []string
	var newUserRole int

	err := DB.Transaction(func(tx *gorm.DB) error {
		var target User
		if err := tx.Select("id", "username", "role", "status").Where("id = ?", targetUserID).First(&target).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("用户不存在")
			}
			return err
		}
		if target.Role == common.RoleRootUser {
			return errors.New("不能修改超级管理员的角色")
		}

		var prevRoles []AdminRole
		_ = tx.Table("admin_roles").
			Joins("INNER JOIN user_admin_roles ON user_admin_roles.role_id = admin_roles.id").
			Where("user_admin_roles.user_id = ?", targetUserID).
			Order("admin_roles.id ASC").
			Find(&prevRoles).Error
		for _, r := range prevRoles {
			prevRoleNames = append(prevRoleNames, r.Name)
		}

		if len(uniqueIDs) > 0 {
			if err := tx.Where("id IN ?", uniqueIDs).Order("id ASC").Find(&assignedRoles).Error; err != nil {
				return err
			}
			if len(assignedRoles) != len(uniqueIDs) {
				return errors.New("包含不存在的后台角色")
			}
		}

		if err := tx.Where("user_id = ?", targetUserID).Delete(&UserAdminRole{}).Error; err != nil {
			return err
		}
		for _, role := range assignedRoles {
			binding := UserAdminRole{
				UserId:     targetUserID,
				RoleId:     role.Id,
				AssignedBy: actorID,
			}
			if err := tx.Create(&binding).Error; err != nil {
				return err
			}
		}

		newUserRole = common.RoleCommonUser
		if len(assignedRoles) > 0 {
			newUserRole = common.RoleAdminUser
		}
		if target.Role != newUserRole {
			if err := tx.Model(&User{}).Where("id = ?", targetUserID).Update("role", newUserRole).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}

	_ = InvalidateUserAndTokenCaches(targetUserID)
	InvalidateUserAdminAccess(targetUserID)
	// Role membership changes are security-sensitive: bump the shared version so
	// a concurrent request on another node cannot re-cache pre-change permissions.
	InvalidateAllAdminAccess()

	summaries := make([]AdminRoleSummary, 0, len(assignedRoles))
	nextNames := make([]string, 0, len(assignedRoles))
	for _, r := range assignedRoles {
		summaries = append(summaries, AdminRoleSummary{
			Id:      r.Id,
			Code:    r.Code,
			Name:    r.Name,
			Enabled: r.Enabled,
		})
		nextNames = append(nextNames, r.Name)
	}

	prevLabel := "普通用户"
	if len(prevRoleNames) > 0 {
		prevLabel = strings.Join(prevRoleNames, "、")
	}
	nextLabel := "普通用户"
	if len(nextNames) > 0 {
		nextLabel = strings.Join(nextNames, "、")
	}
	RecordLogWithAdminInfo(targetUserID, LogTypeManage,
		fmt.Sprintf("超级管理员调整用户角色：从「%s」变更为「%s」", prevLabel, nextLabel),
		map[string]any{
			"admin_id":       actorID,
			"admin_username": actorUsername,
			"role_ids":       uniqueIDs,
		},
	)

	return summaries, newUserRole, nil
}

// ClearUserAdminRolesTx removes all admin role bindings for a user inside an existing transaction.
func ClearUserAdminRolesTx(tx *gorm.DB, userID int) error {
	if tx == nil || userID <= 0 || !hasAdminRBACTables(tx) {
		return nil
	}
	return tx.Where("user_id = ?", userID).Delete(&UserAdminRole{}).Error
}

// EnsureUserHasLegacyAdminRole binds a newly promoted admin (via legacy promote action)
// to legacy_admin if RBAC tables are active and the user has no roles yet.
func EnsureUserHasLegacyAdminRole(userID int, actorID int) error {
	if userID <= 0 || !HasAdminRBACTables() {
		return nil
	}
	var count int64
	if err := DB.Model(&UserAdminRole{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	var legacyRole AdminRole
	if err := DB.Where("code = ?", constant.AdminRoleCodeLegacyAdmin).First(&legacyRole).Error; err != nil {
		return err
	}
	if err := DB.Create(&UserAdminRole{
		UserId:     userID,
		RoleId:     legacyRole.Id,
		AssignedBy: actorID,
	}).Error; err != nil {
		return err
	}
	InvalidateUserAdminAccess(userID)
	return nil
}

// AttachUsersAdminRoles loads assigned admin role summaries onto a slice of users.
func AttachUsersAdminRoles(users []*User) error {
	return AttachUsersAdminRolesTx(DB, users)
}

// AttachUsersAdminRolesTx loads assigned admin role summaries using the supplied DB/tx.
func AttachUsersAdminRolesTx(tx *gorm.DB, users []*User) error {
	if len(users) == 0 || tx == nil || !hasAdminRBACTables(tx) {
		return nil
	}
	ids := make([]int, 0, len(users))
	seen := make(map[int]struct{}, len(users))
	for _, u := range users {
		if u == nil || u.Id <= 0 {
			continue
		}
		if _, ok := seen[u.Id]; ok {
			continue
		}
		seen[u.Id] = struct{}{}
		ids = append(ids, u.Id)
	}
	if len(ids) == 0 {
		return nil
	}

	type bindingRow struct {
		UserId  int
		RoleId  int
		Code    string
		Name    string
		Enabled bool
	}
	var rows []bindingRow
	err := tx.Table("user_admin_roles").
		Select("user_admin_roles.user_id AS user_id, admin_roles.id AS role_id, admin_roles.code AS code, admin_roles.name AS name, admin_roles.enabled AS enabled").
		Joins("INNER JOIN admin_roles ON admin_roles.id = user_admin_roles.role_id").
		Where("user_admin_roles.user_id IN ?", ids).
		Order("admin_roles.id ASC").
		Scan(&rows).Error
	if err != nil {
		return err
	}
	byUser := make(map[int][]AdminRoleSummary, len(ids))
	for _, row := range rows {
		byUser[row.UserId] = append(byUser[row.UserId], AdminRoleSummary{
			Id:      row.RoleId,
			Code:    row.Code,
			Name:    row.Name,
			Enabled: row.Enabled,
		})
	}
	for _, u := range users {
		if u == nil {
			continue
		}
		if list, ok := byUser[u.Id]; ok {
			u.AdminRoles = list
		} else {
			u.AdminRoles = nil
		}
	}
	return nil
}

// TokenChannelOwnOnly resolves the current scope for an explicit channel
// selection, including persisted limits. Revocation or lookup failure must
// never turn a restricted token into an unrestricted one.
func TokenChannelOwnOnly(userID int) (bool, error) {
	if !HasAdminRBACTables() {
		return false, nil
	}
	access, err := ResolveUserAdminAccess(userID, common.RoleCommonUser)
	if err != nil {
		return false, err
	}
	if !access.HasPermission(constant.PermRelaySpecifyChannel) {
		return false, errors.New("无权指定渠道")
	}
	return !access.HasPermission(constant.PermChannelRead) && access.HasPermission(constant.PermChannelReadOwn), nil
}
