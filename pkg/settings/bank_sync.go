package settings

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // timezone database for bank sync timezone in minimal images

	"gopkg.in/ini.v1"
)

const defaultBankSyncTimezone = "Europe/Kyiv"

// BankSyncConfig represents bank sync (monobank webhook) configuration
type BankSyncConfig struct {
	Enabled bool

	// MonoWebhookBaseUrl is the public url of webhook without token, e.g. https://example.com/mono-webhook
	MonoWebhookBaseUrl string

	// MonoSpoolUrl is the queue of webhooks saved by reverse proxy while server was down, empty to disable
	MonoSpoolUrl string

	// LegacyWebhookUid is the owner of the legacy webhook path without token, 0 to disable it
	LegacyWebhookUid int64

	// TimezoneName is used for utc offset of created transactions. A name, not *time.Location:
	// the config must stay gob-cloneable, otherwise the boot log prints it without masking secrets.
	TimezoneName string
}

// Location returns the bank sync timezone, UTC if the name is invalid (it is checked on load)
func (c BankSyncConfig) Location() *time.Location {
	location, err := time.LoadLocation(c.TimezoneName)

	if err != nil {
		return time.UTC
	}

	return location
}

func loadBankSyncConfiguration(config *Config, configFile *ini.File, sectionName string) error {
	config.BankSync.Enabled = getConfigItemBoolValue(configFile, sectionName, "enable", false)
	config.BankSync.MonoWebhookBaseUrl = strings.TrimRight(getConfigItemStringValue(configFile, sectionName, "mono_webhook_base_url"), "/")
	config.BankSync.MonoSpoolUrl = getConfigItemStringValue(configFile, sectionName, "mono_spool_url")
	legacyWebhookUid := getConfigItemStringValue(configFile, sectionName, "legacy_webhook_uid")

	if legacyWebhookUid != "" {
		uid, err := strconv.ParseInt(legacyWebhookUid, 10, 64)

		if err != nil || uid < 0 {
			return fmt.Errorf("invalid bank sync legacy webhook uid \"%s\"", legacyWebhookUid)
		}

		config.BankSync.LegacyWebhookUid = uid
	}

	timezoneName := getConfigItemStringValue(configFile, sectionName, "timezone", defaultBankSyncTimezone)
	if _, err := time.LoadLocation(timezoneName); err != nil {
		return fmt.Errorf("invalid bank sync timezone \"%s\": %w", timezoneName, err)
	}

	config.BankSync.TimezoneName = timezoneName

	return nil
}
