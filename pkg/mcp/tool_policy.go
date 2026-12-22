package mcp

import (
	"errors"

	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/errs"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/utils"
)

// Fork: read-only mode, tool annotations and tool errors readable by the model.

// readOnlyTools lists the tools which never change data. It is an explicit list on purpose: a tool
// which is not here (e.g. a new one after rebasing on upstream) is unavailable in the read-only mode.
var readOnlyTools = map[string]bool{
	MCPQueryTransactionsToolHandler.Name():             true,
	MCPQueryAllAccountsToolHandler.Name():              true,
	MCPQueryAllAccountsBalanceToolHandler.Name():       true,
	MCPQueryAllTransactionCategoriesToolHandler.Name(): true,
	MCPQueryAllTransactionTagsToolHandler.Name():       true,
	MCPQueryLatestExchangeRatesToolHandler.Name():      true,
	MCPQueryStatisticsToolHandler.Name():               true,
	MCPQueryNetWorthToolHandler.Name():                 true,
}

// MCPToolAnnotations defines the hints about the behavior of a tool in the MCP
type MCPToolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
}

// newToolAnnotations returns the hints of the tool. No tool of this server modifies or deletes existing
// data except those unknown to the fork, which are reported as destructive to be on the safe side.
func newToolAnnotations(name string) *MCPToolAnnotations {
	readOnly := readOnlyTools[name]

	return &MCPToolAnnotations{
		ReadOnlyHint:    readOnly,
		DestructiveHint: !readOnly && name != MCPAddTransactionToolHandler.Name(),
	}
}

// toolInputError is an error in the arguments of a tool, its text is shown to the model
type toolInputError string

// Error returns the error message
func (e toolInputError) Error() string {
	return string(e)
}

// newToolErrorResponse returns a failed tool call as a result, so that the model sees the reason and is
// able to correct the arguments. Unexpected errors are only logged, their text does not leave the server.
func newToolErrorResponse(c core.Context, toolName string, err error) *MCPCallToolResponse[MCPTextContent] {
	var message string
	var inputError toolInputError

	if errors.As(err, &inputError) {
		message = inputError.Error()
	} else {
		message = utils.GetDisplayErrorMessage(errs.Or(err, errs.ErrOperationFailed))
	}

	log.Warnf(c, "[tool_policy.newToolErrorResponse] tool \"%s\" failed, because %s", toolName, err.Error())

	return &MCPCallToolResponse[MCPTextContent]{
		Content: []*MCPTextContent{NewMCPTextContent(message)},
		IsError: true,
	}
}
