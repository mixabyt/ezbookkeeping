package cmd

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/urfave/cli/v3"

	"github.com/mayswind/ezbookkeeping/pkg/api"
	"github.com/mayswind/ezbookkeeping/pkg/banksync/spool"
	"github.com/mayswind/ezbookkeeping/pkg/banksync/toolimport"
	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/datastore"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/services"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
)

// bankSyncSpoolInterval is how often the spool of webhooks received while the server was down is checked
const bankSyncSpoolInterval = 5 * time.Minute

// BankSync represents the bank sync command (fork)
var BankSync = &cli.Command{
	Name:  "bank-sync",
	Usage: "Bank sync (monobank webhook) maintenance",
	Commands: []*cli.Command{
		{
			Name:   "inspect",
			Usage:  "Show users of an ezbk-tool database and the ezBookkeeping users their API tokens belong to",
			Action: bindAction(inspectToolDatabase),
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "sqlite", Required: true, Usage: "Path to ezbk-tool SQLite database (opened read-only)"},
			},
		},
		{
			Name:   "import",
			Usage:  "Import rules, account mappings, webhook tokens and transactions from an ezbk-tool database",
			Action: bindAction(importToolDatabase),
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "sqlite", Required: true, Usage: "Path to ezbk-tool SQLite database (opened read-only)"},
				&cli.StringFlag{Name: "user-map", Required: true, Usage: "Tool user id to ezBookkeeping uid, e.g. 1:3848...,3:3849..."},
				&cli.BoolFlag{Name: "dry-run", Usage: "Count what would be imported and roll back"},
			},
		},
	},
}

func updateBankSyncTablesStructure(c core.Context) error {
	userDataTables := []any{
		new(models.BankSyncUserSetting),
		new(models.BankSyncJob),
		new(models.BankSyncAccountMapping),
		new(models.BankSyncMccRule),
		new(models.BankSyncMerchantRule),
		new(models.BankSyncUnmappedKey),
	}

	for _, table := range userDataTables {
		if err := datastore.Container.UserDataStore.SyncStructs(table); err != nil {
			return err
		}
	}

	if err := datastore.Container.UserStore.SyncStructs(new(models.BankSyncBankCategoryMcc)); err != nil {
		return err
	}

	log.BootInfof(c, "[bank_sync.updateBankSyncTablesStructure] bank sync tables maintained successfully")

	return nil
}

// startBankSync starts the worker and the spool poller. The spool is drained once before the
// web server starts, so transactions received while the server was down come first.
func startBankSync(c *core.CliContext, config *settings.Config) {
	if !config.BankSync.Enabled {
		return
	}

	workerContext := core.NewNullContext()
	go services.BankSync.RunWorker(workerContext)

	if config.BankSync.MonoWebhookBaseUrl == "" {
		log.BootWarnf(c, "[bank_sync.startBankSync] mono_webhook_base_url is not set, webhook registration from ui is disabled")
	}

	if config.BankSync.MonoSpoolUrl == "" {
		return
	}

	client := spool.NewClient(config.BankSync.MonoSpoolUrl)
	spoolContext := core.NewNullContext()

	if err := spool.Drain(spoolContext, client, api.BankSync.ReplaySpoolRequest); err != nil {
		log.BootWarnf(c, "[bank_sync.startBankSync] startup spool drain failed, because %s", err.Error())
	}

	go func() {
		ticker := time.NewTicker(bankSyncSpoolInterval)
		defer ticker.Stop()

		for range ticker.C {
			if err := spool.Drain(spoolContext, client, api.BankSync.ReplaySpoolRequest); err != nil {
				log.Warnf(spoolContext, "[bank_sync.spool] spool drain failed, because %s", err.Error())
			}
		}
	}()
}

func bindBankSyncWebhookRoutes(router *gin.Engine, config *settings.Config) {
	wrap := func(ginCtx *gin.Context) *core.WebContext {
		return core.WrapWebContext(ginCtx, config.TrustedProxyIPs)
	}

	handler := api.BindMonoWebhook(wrap)
	router.GET(api.MonoWebhookPath, handler)
	router.POST(api.MonoWebhookPath, handler)
	router.GET(api.MonoWebhookPath+"/:token", handler)
	router.POST(api.MonoWebhookPath+"/:token", handler)
}

func bindBankSyncApiRoutes(route *gin.RouterGroup, config *settings.Config) {
	route.GET("/bank_sync/settings/get.json", bindApi(api.BankSync.SettingsGetHandler, config))
	route.POST("/bank_sync/settings/update.json", bindApi(api.BankSync.SettingsUpdateHandler, config))
	route.POST("/bank_sync/mono/webhook/register.json", bindApi(api.BankSync.MonoWebhookRegisterHandler, config))
	route.GET("/bank_sync/pending/list.json", bindApi(api.BankSync.PendingListHandler, config))
	route.GET("/bank_sync/pending/count.json", bindApi(api.BankSync.PendingCountHandler, config))
	route.POST("/bank_sync/jobs/confirm.json", bindApi(api.BankSync.JobConfirmHandler, config))
	route.POST("/bank_sync/jobs/skip.json", bindApi(api.BankSync.JobSkipHandler, config))
	route.POST("/bank_sync/jobs/retry.json", bindApi(api.BankSync.JobRetryHandler, config))
	route.GET("/bank_sync/rules/mcc/list.json", bindApi(api.BankSync.MccRuleListHandler, config))
	route.POST("/bank_sync/rules/mcc/add.json", bindApi(api.BankSync.MccRuleCreateHandler, config))
	route.POST("/bank_sync/rules/mcc/modify.json", bindApi(api.BankSync.MccRuleModifyHandler, config))
	route.GET("/bank_sync/rules/merchant/list.json", bindApi(api.BankSync.MerchantRuleListHandler, config))
	route.POST("/bank_sync/rules/merchant/add.json", bindApi(api.BankSync.MerchantRuleCreateHandler, config))
	route.POST("/bank_sync/rules/merchant/modify.json", bindApi(api.BankSync.MerchantRuleModifyHandler, config))
	route.GET("/bank_sync/account_mappings/list.json", bindApi(api.BankSync.AccountMappingListHandler, config))
	route.POST("/bank_sync/account_mappings/save.json", bindApi(api.BankSync.AccountMappingSaveHandler, config))
}

func inspectToolDatabase(c *core.CliContext) error {
	if _, err := initializeSystem(c); err != nil {
		return err
	}

	reader, err := toolimport.Open(c.String("sqlite"))

	if err != nil {
		return err
	}

	defer reader.Close()

	users, err := reader.Users()

	if err != nil {
		return err
	}

	fmt.Printf("%-8s %-20s %-22s %-20s %-10s %s\n", "TOOL ID", "TOOL LOGIN", "TOKEN UID", "EZB USERNAME", "MODE", "JOBS")

	for _, user := range users {
		username := "-"

		if user.TokenUid > 0 {
			if ezbUser, err := services.Users.GetUserById(c, user.TokenUid); err == nil {
				username = ezbUser.Username
			} else {
				username = "(not found)"
			}
		}

		data, err := reader.UserData(user)

		if err != nil {
			return err
		}

		fmt.Printf("%-8d %-20s %-22d %-20s %-10s %d\n", user.Id, user.Login, user.TokenUid, username, user.MappingMode, len(data.Jobs))
	}

	return nil
}

func importToolDatabase(c *core.CliContext) error {
	if _, err := initializeSystem(c); err != nil {
		return err
	}

	userMap, err := parseUserMap(c.String("user-map"))

	if err != nil {
		return err
	}

	dryRun := c.Bool("dry-run")
	reader, err := toolimport.Open(c.String("sqlite"))

	if err != nil {
		return err
	}

	defer reader.Close()

	users, err := reader.Users()

	if err != nil {
		return err
	}

	toolUsers := make(map[int64]toolimport.User, len(users))

	for _, user := range users {
		toolUsers[user.Id] = user
	}

	toolIds := make([]int64, 0, len(userMap))

	for toolId := range userMap {
		toolIds = append(toolIds, toolId)
	}

	sort.Slice(toolIds, func(i, j int) bool { return toolIds[i] < toolIds[j] })

	// validate the whole map before writing anything
	for _, toolId := range toolIds {
		uid := userMap[toolId]

		if _, ok := toolUsers[toolId]; !ok {
			return fmt.Errorf("tool user %d does not exist", toolId)
		}

		if _, err := services.Users.GetUserById(c, uid); err != nil {
			return fmt.Errorf("ezBookkeeping user %d: %w", uid, err)
		}

		if tokenUid := toolUsers[toolId].TokenUid; tokenUid > 0 && tokenUid != uid {
			return fmt.Errorf("tool user %d writes with the token of uid %d, not %d", toolId, tokenUid, uid)
		}
	}

	if dryRun {
		fmt.Println("DRY RUN: nothing will be saved")
	}

	for _, toolId := range toolIds {
		uid := userMap[toolId]
		data, err := reader.UserData(toolUsers[toolId])

		if err != nil {
			return err
		}

		stats, err := services.BankSync.ImportToolUserData(c, uid, data, dryRun)

		if err != nil {
			return fmt.Errorf("import tool user %d into uid %d: %w", toolId, uid, err)
		}

		fmt.Printf("tool user %d (%s) -> uid %d: jobs %d (existing %d) %v, mcc rules %d (existing %d), merchant rules %d (existing %d), account mappings %d, unmapped keys %d (existing %d)\n",
			toolId, toolUsers[toolId].Login, uid, stats.Jobs, stats.JobsExisting, stats.JobsByStatus,
			stats.MccRules, stats.MccRulesExisting, stats.MerchantRules, stats.MerchantRulesExisting,
			stats.AccountMappings, stats.UnmappedKeys, stats.UnmappedKeysExisting)
	}

	bankCategories, err := reader.BankCategoryMccs()

	if err != nil {
		return err
	}

	imported, err := services.BankSync.ImportBankCategoryMccs(c, bankCategories, dryRun)

	if err != nil {
		return err
	}

	fmt.Printf("bank category mappings: %d of %d imported\n", imported, len(bankCategories))

	return nil
}

func parseUserMap(value string) (map[int64]int64, error) {
	result := make(map[int64]int64)

	for _, pair := range strings.Split(value, ",") {
		pair = strings.TrimSpace(pair)

		if pair == "" {
			continue
		}

		toolPart, uidPart, found := strings.Cut(pair, ":")
		toolId, err1 := strconv.ParseInt(strings.TrimSpace(toolPart), 10, 64)
		uid, err2 := strconv.ParseInt(strings.TrimSpace(uidPart), 10, 64)

		if !found || err1 != nil || err2 != nil || toolId <= 0 || uid <= 0 {
			return nil, fmt.Errorf("invalid user map entry %q, expected <tool user id>:<uid>", pair)
		}

		result[toolId] = uid
	}

	if len(result) == 0 {
		return nil, fmt.Errorf("user map is empty")
	}

	return result, nil
}
