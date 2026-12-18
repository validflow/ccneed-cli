package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"
	"github.com/validflow/ccneed-cli/internal/api"
	"github.com/validflow/ccneed-cli/internal/resources"
)

// kbStatusCommand 只查询指定知识库的一次采集及其结算。
//
// Args:
//
//	connection: 当前用户选择的服务连接。
//
// Returns:
//
//	必须提供两个原始编号的只读命令。
func kbStatusCommand(connection *connectionConfig) *cobra.Command {
	var kbID, runID int64
	command := &cobra.Command{Use: "status", Short: "Read one collection run and its settlement", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if kbID <= 0 || runID <= 0 {
			return &api.Error{Code: "invalid_input"}
		}
		client, err := connection.client(cmd.Context())
		if err != nil {
			return err
		}
		result, err := resources.New(client).CollectionRun(cmd.Context(), kbID, runID)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
	}}
	command.Flags().Int64Var(&kbID, "kb-id", 0, "Knowledge base ID returned by kb start")
	command.Flags().Int64Var(&runID, "task-run-id", 0, "Original task run ID returned by kb start")
	return command
}
