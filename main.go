package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	grouphealth "github.com/QuantumNous/new-api/pkg/group_health"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/router"
	"github.com/QuantumNous/new-api/service"
	_ "github.com/QuantumNous/new-api/setting/performance_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"

	_ "net/http/pprof"
)

//go:embed web/dist
var buildFS embed.FS

//go:embed web/dist/index.html
var indexPage []byte

func main() {
	startTime := time.Now()

	err := InitResources()
	if err != nil {
		common.FatalLog("failed to initialize resources: " + err.Error())
		return
	}

	if os.Getenv("MASTER_LEASE_FENCE_FILE") != "" && (!common.IsMasterNode || !common.RedisEnabled || common.RDB == nil) {
		common.FatalLog("blue-green slots require a master-eligible node and shared Redis; refusing unfenced startup")
	}
	common.SysLog("New API " + common.Version + " started")
	if os.Getenv("GIN_MODE") != "debug" {
		gin.SetMode(gin.ReleaseMode)
	}
	if common.DebugEnabled {
		common.SysLog("running in debug mode")
	}

	if common.RedisEnabled {
		// for compatibility with old versions
		common.MemoryCacheEnabled = true
	}
	if common.MemoryCacheEnabled {
		common.SysLog("memory cache enabled")
		common.SysLog(fmt.Sprintf("sync frequency: %d seconds", common.SyncFrequency))

		// Add panic recovery and retry for InitChannelCache
		func() {
			defer func() {
				if r := recover(); r != nil {
					common.SysLog(fmt.Sprintf("InitChannelCache panic: %v, retrying once", r))
					// Retry once
					_, _, fixErr := model.FixAbility()
					if fixErr != nil {
						common.FatalLog(fmt.Sprintf("InitChannelCache failed: %s", fixErr.Error()))
					}
				}
			}()
			model.InitChannelCache()
		}()

		go model.SyncChannelCache(common.SyncFrequency)
	}

	// 热更新配置
	go model.SyncOptions(common.SyncFrequency)
	// Route health snapshot and attempt flushing; observation only.
	routeinsight.Start()

	// Per-process caches, switches and queues must be live even on a standby.
	model.UpdateQuotaData()
	perfmetrics.Init()
	model.StartOpenRouterFinanceSnapshotTask()
	model.StartCashAccountingService()
	model.StartCashReportSnapshotTask()
	service.StartSlowTTFTBaselineTask()
	service.StartInviteCommissionSettlementTask()
	service.StartQuotaNoticeTask()
	service.StartAnnouncementEmailTask()
	controller.StartInvoiceEmailTask()
	service.StartRouteOutageTask()

	var channelUpdateFrequency int
	frequency := os.Getenv("CHANNEL_UPDATE_FREQUENCY")
	if frequency != "" {
		channelUpdateFrequency, err = strconv.Atoi(frequency)
		if err != nil {
			common.FatalLog("failed to parse CHANNEL_UPDATE_FREQUENCY: " + err.Error())
		}
	}

	// Wire task polling adaptor factory (breaks service -> relay import cycle)
	service.GetTaskAdaptorFunc = func(platform constant.TaskPlatform) service.TaskPollingAdaptor {
		a := relay.GetTaskAdaptor(platform)
		if a == nil {
			return nil
		}
		return a
	}
	service.AcquireTaskPollingChannelCapacityFunc = func(channel *model.Channel, requestID string) (func(), bool) {
		admission := middleware.AcquireChannelCapacityForChannel(channel, requestID)
		return admission.Release, admission.Acquired
	}

	if os.Getenv("BATCH_UPDATE_ENABLED") == "true" {
		common.BatchUpdateEnabled = true
		common.SysLog("batch update enabled with interval " + strconv.Itoa(common.BatchUpdateInterval) + "s")
		model.InitBatchUpdater()
	}

	leaseCtx, cancelMasterLease := context.WithCancel(context.Background())
	startMasterBackgroundTasks := func() {
		if frequency != "" {
			go controller.AutomaticallyUpdateChannels(channelUpdateFrequency)
		}
		startMasterSchedulers()
	}
	go model.WatchRetirements(leaseCtx)
	masterLease := common.StartMasterLease(leaseCtx, startMasterBackgroundTasks)
	shutdownTimeout := resolveShutdownTimeout(os.Getenv("SHUTDOWN_TIMEOUT"))

	if os.Getenv("ENABLE_PPROF") == "true" {
		gopool.Go(func() {
			log.Println(http.ListenAndServe("0.0.0.0:8005", nil))
		})
		go common.Monitor()
		common.SysLog("pprof enabled")
	}

	if err := common.StartPyroScope(); err != nil {
		common.SysError(fmt.Sprintf("start pyroscope error : %v", err))
	}

	// Initialize HTTP server
	server := gin.New()
	configureTrustedProxies(server)
	server.Use(middleware.PanicRecover())
	// This will cause SSE not to work!!!
	//server.Use(gzip.Gzip(gzip.DefaultCompression))
	server.Use(middleware.RequestId())
	server.Use(middleware.PoweredBy())
	server.Use(middleware.I18n())
	server.Use(middleware.IPBlacklist())
	middleware.SetUpLogger(server)
	// Initialize session store
	store := cookie.NewStore([]byte(common.SessionSecret))
	store.Options(sessions.Options{
		Path:     "/",
		MaxAge:   2592000, // 30 days
		HttpOnly: true,
		Secure:   false,
		SameSite: http.SameSiteStrictMode,
	})
	server.Use(sessions.Sessions("session", store))

	indexPage = common.InjectAnalyticsConfig(indexPage)

	// 加载 SEO 阶段 2 预渲染产物（来自 web/scripts/prerender.mjs 输出），未生成时自动旁路。
	service.LoadPrerendered(buildFS)

	// 设置路由
	router.SetRouter(server, buildFS, indexPage)
	var port = os.Getenv("PORT")
	if port == "" {
		port = strconv.Itoa(*common.Port)
	}

	// Log startup success message
	common.LogStartupSuccess(startTime, port)

	// Let active requests finish before persisting the final health snapshots.
	// Hard kills can still lose samples that have not been persisted.
	shutdownSignal, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	httpServer := &http.Server{Addr: ":" + port, Handler: server.Handler()}
	serverErrors := make(chan error, 1)
	go func() { serverErrors <- httpServer.ListenAndServe() }()
	select {
	case err = <-serverErrors:
	case <-shutdownSignal.Done():
		stop()
	}
	shutdownApplication(shutdownTimeout, shutdownSteps{
		shutdownHTTP: httpServer.Shutdown,
		cancelLease:  cancelMasterLease,
		releaseLease: masterLease.Release,
		flushBatch:   model.FlushBatchUpdater,
		flushQuota: func() {
			common.OptionMapRWMutex.RLock()
			enabled := common.DataExportEnabled
			common.OptionMapRWMutex.RUnlock()
			if enabled {
				model.FlushQuotaDataCache()
			} else {
				model.StopQuotaDataUpdater()
			}
		},
		flushHealth:     grouphealth.Flush,
		flushRoute:      routeinsight.Flush,
		flushContentLog: service.FlushContentLogWriter,
		closeDB:         model.CloseDB,
	})
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		common.FatalLog("failed to start HTTP server: " + err.Error())
	}
}

// All process-independent maintenance belongs behind the same election, including
// immediate first ticks, H3 submission recovery and single-use credential refresh.
func startMasterSchedulers() {
	model.StartUserBalanceSnapshotTask()
	model.StartUpstreamAccountSyncTask()
	go controller.AutomaticallyTestChannels()
	model.StartGroupHealthProbeHistoryTask()
	go controller.AutomaticallyCheckPendingDisableChannels()
	service.StartCodexCredentialAutoRefreshTask()
	service.StartCRSObserverSyncTask()
	service.StartContentSafetyMaintenanceTask()
	service.StartInviteStatementIssuingTask()
	service.StartInvitePoolAdjustmentTask()
	service.StartInviteTierPromotionTask()
	controller.StartWalletAutoTopupTask()
	service.StartSubscriptionQuotaResetTask()
	service.StartChannelPeriodQuotaResetTask()
	controller.StartChannelUpstreamModelUpdateTask()
	controller.StartModelCapabilitySyncTask()
	controller.StartRetirementDiscovery()
	controller.StartOfficialReasoningCatalogTask()
	controller.StartModelDescriptionTranslationTask()
	service.StartLogRetentionTask()
	service.StartContentLogRetentionTask()
	service.StartPulseBenefitLogTask()
	service.StartEnterpriseMaintenanceTask()
	service.StartTicketAutoTransitionTask()
	go controller.RecoverH3Submissions()
	if constant.UpdateTask {
		gopool.Go(controller.UpdateMidjourneyTaskBulk)
		gopool.Go(controller.UpdateTaskBulk)
	}
}

func resolveShutdownTimeout(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 30 * time.Second
	}
	seconds, err := strconv.ParseInt(raw, 10, 64)
	// ParseInt can report range before seeing a later non-digit.
	digits := strings.TrimPrefix(raw, "+")
	positiveOverflow := errors.Is(err, strconv.ErrRange) && strings.Trim(digits, "0123456789") == ""
	if (err != nil && !positiveOverflow) || seconds <= 0 {
		common.SysError("invalid SHUTDOWN_TIMEOUT; using 30 seconds")
		return 30 * time.Second
	}
	if seconds > 3600 {
		common.SysError("SHUTDOWN_TIMEOUT exceeds 3600 seconds; clamping to 3600")
		return time.Hour
	}
	return time.Duration(seconds) * time.Second
}

type shutdownSteps struct {
	shutdownHTTP                             func(context.Context) error
	cancelLease                              func()
	releaseLease                             func(context.Context)
	flushBatch, flushQuota                   func()
	flushHealth, flushRoute, flushContentLog func(context.Context) error
	closeDB                                  func() error
}

func shutdownApplication(grace time.Duration, steps shutdownSteps) {
	ctx, cancel := context.WithTimeout(context.Background(), grace)
	if err := steps.shutdownHTTP(ctx); err != nil {
		common.SysError("HTTP shutdown exceeded grace period: " + err.Error())
	}
	cancel()
	steps.cancelLease()
	ctx, cancel = context.WithTimeout(context.Background(), 3*time.Second)
	steps.releaseLease(ctx)
	cancel()
	steps.flushBatch()
	steps.flushQuota()
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	if err := steps.flushHealth(ctx); err != nil {
		common.SysError("failed to flush group health metrics: " + err.Error())
	}
	if err := steps.flushRoute(ctx); err != nil {
		common.SysError("failed to flush route insight metrics: " + err.Error())
	}
	if steps.flushContentLog != nil {
		if err := steps.flushContentLog(ctx); err != nil {
			common.SysError("failed to flush request content logs: " + err.Error())
		}
	}
	cancel()
	if err := steps.closeDB(); err != nil {
		common.FatalLog("failed to close database: " + err.Error())
	}
}

func configureTrustedProxies(server *gin.Engine) {
	raw := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES"))
	if raw == "" {
		common.SysLog("TRUSTED_PROXIES not set; registration IP audit uses Gin default proxy trust behavior")
		return
	}
	if strings.EqualFold(raw, "none") {
		if err := server.SetTrustedProxies(nil); err != nil {
			common.SysError("failed to configure TRUSTED_PROXIES=none: " + err.Error())
		}
		return
	}

	proxies := make([]string, 0)
	for _, item := range strings.Split(raw, ",") {
		proxy := strings.TrimSpace(item)
		if proxy != "" {
			proxies = append(proxies, proxy)
		}
	}
	if len(proxies) == 0 {
		common.SysLog("TRUSTED_PROXIES is empty after parsing; keep Gin default proxy trust behavior")
		return
	}
	if err := server.SetTrustedProxies(proxies); err != nil {
		common.SysError("failed to configure TRUSTED_PROXIES: " + err.Error())
	}
}

func InitResources() error {
	// Initialize resources here if needed
	// This is a placeholder function for future resource initialization
	err := godotenv.Load(".env")
	if err != nil {
		if common.DebugEnabled {
			common.SysLog("No .env file found, using default environment variables. If needed, please create a .env file and set the relevant variables.")
		}
	}

	// 加载环境变量
	common.InitEnv()

	logger.SetupLogger()

	// Initialize model settings
	ratio_setting.InitRatioSettings()

	// 注册 relay HTTP 客户端重建钩子，使 performance_setting 中的超时变更能即时生效
	// （避免 model/setting → service 反向依赖；syncToCommon 通过该 hook 触发重建）
	common.ReloadRelayHTTPClients = service.InitHttpClient
	service.InitHttpClient()

	service.InitTokenEncoders()

	// Initialize SQL Database
	err = model.InitDB()
	if err != nil {
		common.FatalLog("failed to initialize database: " + err.Error())
		return err
	}

	if err := model.RefreshRetirements(context.Background()); err != nil {
		return fmt.Errorf("load model retirement schedule: %w", err)
	}
	model.CheckSetup()

	// Initialize options, should after model.InitDB()
	model.InitOptionMap()

	// 清理旧的磁盘缓存文件
	common.CleanupOldCacheFiles()

	// 初始化模型
	model.GetPricing()

	// Initialize SQL Database
	err = model.InitLogDB()
	if err != nil {
		return err
	}

	// Initialize Content Log Database (optional CONTENT_LOG_SQL_DSN, fail-soft)
	err = model.InitContentLogDB()
	if err != nil {
		return err
	}

	// Initialize Redis
	err = common.InitRedisClient()
	if err != nil {
		return err
	}

	// 启动系统监控
	common.StartSystemMonitor()

	// Initialize i18n
	err = i18n.Init()
	if err != nil {
		common.SysError("failed to initialize i18n: " + err.Error())
		// Don't return error, i18n is not critical
	} else {
		common.SysLog("i18n initialized with languages: " + strings.Join(i18n.SupportedLanguages(), ", "))
	}
	// Register user language loader for lazy loading
	i18n.SetUserLangLoader(model.GetUserLanguage)

	// Load custom OAuth providers from database
	err = oauth.LoadCustomProviders()
	if err != nil {
		common.SysError("failed to load custom OAuth providers: " + err.Error())
		// Don't return error, custom OAuth is not critical
	}

	return nil
}
