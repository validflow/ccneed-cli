package cli

import (
	"encoding/json"
	"time"

	"github.com/spf13/cobra"
	"github.com/validflow/ccneed-cli/internal/api"
	"github.com/validflow/ccneed-cli/internal/localfile"
	"github.com/validflow/ccneed-cli/internal/resources"
)

// kbWatchCommand 在本地期限内轮询知识库采集状态，直到就绪、失败、取消或超时。
//
// Args:
//
//	connection: 当前 origin 的认证连接配置。
//
// Returns:
//
//	知识库采集观察命令。
func kbWatchCommand(connection *connectionConfig) *cobra.Command {
	var id int64
	var output string
	timeout := 5 * time.Minute
	command := &cobra.Command{
		Use:   "watch",
		Short: "Observe a knowledge base crawl until it is ready, failed, canceled, or timeout",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if id <= 0 {
				return &api.Error{Code: "invalid_input"}
			}
			if err := resources.ValidateKBWatchTimeout(timeout); err != nil {
				return err
			}
			if output != "" {
				if _, err := localfile.ValidateOutput(output); err != nil {
					return err
				}
			}
			client, err := connection.client(cmd.Context())
			if err != nil {
				return err
			}
			result, err := resources.New(client).WatchKnowledgeBase(cmd.Context(), id, timeout)
			if err != nil {
				return err
			}
			if output != "" {
				if err := localfile.SaveJSON(result, output); err != nil {
					return err
				}
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
		},
	}
	command.Flags().Int64Var(&id, "kb-id", 0, "Existing owned knowledge-base numeric ID")
	command.Flags().DurationVar(&timeout, "timeout", timeout, "Local observation deadline (1s–10m); does not cancel the cloud crawl")
	command.Flags().StringVar(&output, "output", "", "Optional new file for the final public status snapshot; stdout is unchanged")
	return command
}
