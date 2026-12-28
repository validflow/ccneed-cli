package cli

import (
	"encoding/json"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/validflow/ccneed-cli/internal/api"
	"github.com/validflow/ccneed-cli/internal/localfile"
	"github.com/validflow/ccneed-cli/internal/tasks"
)

// taskReplyCommand 使用一份通用答案文件，不按每个 HITL tool 创建命令格式。
//
// Args:
//
//	connection: 当前 origin 的认证连接配置。
//
// Returns:
//
//	单个结构化确认命令。
func taskReplyCommand(connection *connectionConfig) *cobra.Command {
	var threadID, turnID, actionID, answerFile, output string
	var watch bool
	timeout := 60 * time.Second
	command := &cobra.Command{Use: "reply", Short: "Submit a user-confirmed JSON answer to the current action", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateTaskReplyOptions(cmd, threadID, turnID, actionID, watch, timeout, output); err != nil {
				return err
			}
			answer, err := readAnswerFile(answerFile)
			if err != nil {
				return err
			}
			client, err := connection.client(cmd.Context())
			if err != nil {
				return err
			}
			service := tasks.New(client)
			result, err := service.Reply(cmd.Context(), threadID, turnID, actionID, answer)
			if err != nil {
				return err
			}
			if !watch {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
			}
			watched, err := service.WatchWithOptions(cmd.Context(), threadID, turnID, tasks.WatchOptions{
				Timeout:       timeout,
				AfterActionID: actionID,
			})
			if err != nil {
				return tasks.NewReplyWatchError(threadID, turnID, actionID, err)
			}
			if err := writeTaskSnapshot(cmd, watched, output); err != nil {
				return tasks.NewReplyWatchError(threadID, turnID, actionID, err)
			}
			return nil
		},
	}
	command.Flags().StringVar(&threadID, "thread-id", "", "Root conversation UUID")
	command.Flags().StringVar(&turnID, "turn-id", "", "Durable conversation turn UUID")
	command.Flags().StringVar(&actionID, "action-id", "", "Pending action_id from the latest task snapshot")
	command.Flags().StringVar(&answerFile, "answer-file", "", "Regular JSON file matching resume_schema (maximum 64 KiB)")
	command.Flags().BoolVar(&watch, "watch", false, "After queueing the reply, watch the same turn past this action_id until the next action, terminal state, or timeout")
	command.Flags().DurationVar(&timeout, "timeout", timeout, "Local observation deadline when --watch is enabled (1s–10m); does not cancel the cloud task")
	command.Flags().StringVar(&output, "output", "", "Optional new file for the watched public snapshot when --watch is enabled; stdout is unchanged")
	return command
}

// validateTaskReplyOptions 在提交写请求前验证回合、动作与可选观察选项。
//
// Args:
//
//	cmd: 当前命令实例，用于区分显式传入与默认值。
//	threadID: 根会话 UUID。
//	turnID: 持久化回合 UUID。
//	actionID: 当前待确认动作标识。
//	watch: 回复排队后是否继续观察同一回合。
//	timeout: 观察期限。
//	output: 观察模式下的可选快照输出路径。
//
// Returns:
//
//	参数错误，或 nil。
//
// Errors:
//
//	身份参数、动作标识、观察期限或输出路径不合法时返回安全错误。
func validateTaskReplyOptions(cmd *cobra.Command, threadID, turnID, actionID string, watch bool, timeout time.Duration, output string) error {
	if err := tasks.ValidateIDs(threadID, turnID); err != nil {
		return err
	}
	if err := tasks.ValidateAction(actionID); err != nil {
		return err
	}
	if !watch {
		if cmd.Flags().Changed("timeout") || cmd.Flags().Changed("output") {
			return &api.Error{Code: "invalid_input"}
		}
		return nil
	}
	if err := tasks.ValidateTimeout(timeout); err != nil {
		return err
	}
	if cmd.Flags().Changed("output") {
		if output == "" {
			return &api.Error{Code: "invalid_input"}
		}
		if _, err := localfile.ValidateOutput(output); err != nil {
			return err
		}
	}
	return nil
}

// readAnswerFile 在连接服务前读取有界普通文件，不从参数自然语言猜测答案。
//
// Args:
//
//	filename: 用户指定的普通 JSON 文件；不隐式读取 stdin 或跟随符号链接。
//
// Returns:
//
//	完整结构化答案，或安全错误。
//
// Errors:
//
//	空路径、非常规文件、读取失败或 JSON 不合法时失败。
func readAnswerFile(filename string) (map[string]json.RawMessage, error) {
	if filename == "" {
		return nil, &api.Error{Code: "invalid_input"}
	}
	info, err := os.Lstat(filename)
	if err != nil {
		return nil, &api.Error{Code: "answer_read"}
	}
	if !info.Mode().IsRegular() || info.Size() > 65536 {
		return nil, &api.Error{Code: "invalid_input"}
	}
	file, err := os.Open(filename)
	if err != nil {
		return nil, &api.Error{Code: "answer_read"}
	}
	defer func() { _ = file.Close() }()
	return tasks.ParseAnswer(file)
}
