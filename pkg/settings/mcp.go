package settings

import (
	"gopkg.in/ini.v1"
)

// loadMCPForkConfiguration loads options of the mcp server added by the fork
func loadMCPForkConfiguration(config *Config, configFile *ini.File, sectionName string) {
	config.MCPReadOnly = getConfigItemBoolValue(configFile, sectionName, "read_only", false)
}
